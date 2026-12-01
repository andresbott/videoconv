// Package fsbrowse lists the subfolders of a folder, confined to a set of
// configured root folders.
//
// It is meant for a folder picker: a caller asks for a folder by its absolute
// path and gets its subfolders back, never a file, and never anything outside
// the roots. A path is matched against the roots lexically after cleaning
// (so "/root/a/../../etc" is outside), then its symlinks are resolved one at a
// time and every target must lie inside the root; a link leaving it is
// refused before anything outside is looked at, so the answer never tells
// whether a path outside the roots exists. The folder is finally read through
// an os.Root on the resolved root, which refuses any escape a concurrent
// change could introduce. Symlinked folders, relative or absolute, are listed
// and followed while they stay inside their root; one pointing outside it, or
// nowhere, is not listed.
//
// Hiding dot-folders (Options.Hidden false) only filters them out of a
// listing; it is not access control: a dot-folder inside a root, asked for by
// its path, is listed.
package fsbrowse

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
)

var (
	// ErrNotFound is returned for a path that does not exist.
	ErrNotFound = errors.New("no such folder")
	// ErrNotDirectory is returned for a path that names no folder: a file, a
	// path through a file, a symlink loop or a name too long.
	ErrNotDirectory = errors.New("not a folder")
	// ErrOutsideRoots is returned for a relative path, a path holding a NUL
	// byte, or one outside every root, or whose symlinks lead outside its root
	// at any step, including an escape the os.Root reading the folder refuses.
	ErrOutsideRoots = errors.New("outside the allowed folders")
	// ErrNotReadable is returned for a folder the process may not read.
	ErrNotReadable = errors.New("folder not readable")
)

// Cfg configures a Browser.
type Cfg struct {
	// Roots are the absolute folders the Browser may list, with everything
	// below them. Empty entries are ignored; no roots lists nothing.
	Roots []string
}

// Options tune one listing.
type Options struct {
	// Hidden includes the folders whose name starts with a dot. Without it they
	// are only left out of the listing: a dot-folder asked for by its path is
	// still listed.
	Hidden bool
}

// Entry is one folder of a listing.
type Entry struct {
	// Name is the folder's name; for a root, its whole path.
	Name string
	// Path is the folder's absolute path, to list it next.
	Path string
}

// Listing is the content of one folder.
type Listing struct {
	// Path is the folder listed, cleaned; empty for the list of roots.
	Path string
	// Parent is the folder above Path; empty at a root and for the list of
	// roots, where going up means the list of roots.
	Parent string
	// Entries are the subfolders, sorted by name (case-insensitive); never nil.
	Entries []Entry
}

// Browser lists folders inside its roots. It is safe for concurrent use.
type Browser struct {
	roots []string
}

// New returns a Browser over cfg.Roots. A root must be absolute; it is cleaned
// and duplicates are dropped. A root need not exist yet: a missing one is left
// out of the list of roots and listing it is ErrNotFound.
func New(cfg Cfg) (*Browser, error) {
	b := &Browser{}
	for _, r := range cfg.Roots {
		r = strings.TrimSpace(r)
		if r == "" {
			continue
		}
		if !filepath.IsAbs(r) {
			return nil, fmt.Errorf("fsbrowse: root %q is not an absolute path", r)
		}
		r = filepath.Clean(r)
		if !slices.Contains(b.roots, r) {
			b.roots = append(b.roots, r)
		}
	}
	return b, nil
}

// Roots returns the cleaned roots, in configured order.
func (b *Browser) Roots() []string {
	return slices.Clone(b.roots)
}

// List returns the subfolders of path. An empty path lists the roots that
// exist as folders.
func (b *Browser) List(path string, opts Options) (Listing, error) {
	if path == "" {
		return b.listRoots(), nil
	}
	if !filepath.IsAbs(path) {
		return Listing{}, fmt.Errorf("%w: %q is not an absolute path", ErrOutsideRoots, path)
	}
	if strings.ContainsRune(path, 0) {
		return Listing{}, fmt.Errorf("%w: %q holds a NUL byte", ErrOutsideRoots, path)
	}
	path = filepath.Clean(path)
	root, ok := b.rootOf(path)
	if !ok {
		return Listing{}, fmt.Errorf("%w: %q", ErrOutsideRoots, path)
	}
	sc, err := newScope(root)
	if err != nil {
		return Listing{}, err
	}
	rest, err := filepath.Rel(root, path)
	if err != nil {
		return Listing{}, fmt.Errorf("%w: %q", ErrOutsideRoots, path)
	}
	rel, err := sc.follow(rest, path)
	if err != nil {
		return Listing{}, err
	}
	entries, err := sc.readSubfolders(rel, path, opts)
	if err != nil {
		return Listing{}, err
	}
	l := Listing{Path: path, Entries: entries}
	if path != root {
		l.Parent = filepath.Dir(path)
	}
	return l, nil
}

// listRoots lists the roots that exist as folders, sorted.
func (b *Browser) listRoots() Listing {
	entries := []Entry{}
	for _, r := range b.roots {
		if info, err := os.Stat(r); err == nil && info.IsDir() {
			entries = append(entries, Entry{Name: r, Path: r})
		}
	}
	sortEntries(entries)
	return Listing{Entries: entries}
}

// rootOf returns the outermost root holding path lexically, so that going up
// from a nested root stays inside the outer one.
func (b *Browser) rootOf(path string) (string, bool) {
	best := ""
	for _, r := range b.roots {
		if within(r, path) && (best == "" || len(r) < len(best)) {
			best = r
		}
	}
	return best, best != ""
}

// maxLinks bounds the symlinks followed resolving one path, as Linux does.
const maxLinks = 40

// scope is a root with its symlinks resolved.
type scope struct {
	root, real string
}

// newScope resolves the symlinks of root. Resolving first lets an absolute
// symlink that stays inside the root be followed, which an os.Root refuses.
func newScope(root string) (scope, error) {
	resolved, err := filepath.EvalSymlinks(root)
	if err != nil {
		return scope{}, classify(err, root)
	}
	return scope{root: root, real: resolved}, nil
}

// follow resolves rest, relative to the root, one component at a time the way
// the kernel does, and returns its target relative to the resolved root, free
// of symlinks. It never looks outside the root: a symlink whose target leaves
// it is ErrOutsideRoots before anything there is read, so the answer is the
// same whether the target exists or not, even when a later link would lead
// back in. Only the folders above the root are crossed, on the way down an
// absolute target, and the root as configured stands for its resolved path.
// path is the path as asked, for the errors.
func (sc scope) follow(rest, path string) (string, error) {
	sep := string(filepath.Separator)
	cur := sc.real
	todo := strings.Split(rest, sep)
	for links := 0; len(todo) > 0; {
		name := todo[0]
		todo = todo[1:]
		next, target, err := sc.step(cur, name, len(todo) > 0, path)
		if err != nil {
			return "", err
		}
		if target == "" {
			cur = next
			continue
		}
		if links++; links > maxLinks {
			return "", fmt.Errorf("%w: %q has too many symlinks", ErrNotDirectory, path)
		}
		if filepath.IsAbs(target) {
			cur = sep
		}
		todo = append(strings.Split(target, sep), todo...)
	}
	if !within(sc.real, cur) {
		return "", fmt.Errorf("%w: %q", ErrOutsideRoots, path)
	}
	return filepath.Rel(sc.real, cur)
}

// step moves from the folder cur to its entry name and returns the folder
// reached or, when name is a symlink, its target, to be followed from cur.
// more tells whether components follow name, which must then be a folder.
func (sc scope) step(cur, name string, more bool, path string) (next, target string, err error) {
	switch name {
	case "", ".":
		return cur, "", nil
	case "..":
		return filepath.Dir(cur), "", nil
	}
	next = filepath.Join(cur, name)
	if next == sc.root {
		return sc.real, "", nil
	}
	if !within(sc.real, next) && !within(next, sc.real) && !within(next, sc.root) {
		return "", "", fmt.Errorf("%w: %q", ErrOutsideRoots, path)
	}
	info, err := os.Lstat(next)
	if err != nil {
		return "", "", classify(err, path)
	}
	if info.Mode()&fs.ModeSymlink != 0 {
		target, err = os.Readlink(next)
		if err != nil {
			return "", "", classify(err, path)
		}
		return cur, target, nil
	}
	if more && !info.IsDir() {
		return "", "", fmt.Errorf("%w: %q goes through a file", ErrNotDirectory, path)
	}
	return next, "", nil
}

// readSubfolders reads the folder rel of the resolved root through an os.Root,
// which refuses every escape a concurrent change could introduce, and returns
// its subfolders. path is the folder's absolute path as asked, the base
// of the entries' paths.
func (sc scope) readSubfolders(rel, path string, opts Options) ([]Entry, error) {
	r, err := os.OpenRoot(sc.real)
	if err != nil {
		return nil, classify(err, sc.root)
	}
	defer func() { _ = r.Close() }()

	info, err := r.Stat(rel)
	if err != nil {
		return nil, classifyInRoot(err, path)
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("%w: %q", ErrNotDirectory, path)
	}
	f, err := r.Open(rel)
	if err != nil {
		return nil, classifyInRoot(err, path)
	}
	defer func() { _ = f.Close() }()
	des, err := f.ReadDir(-1)
	if err != nil {
		return nil, classify(err, path)
	}

	entries := []Entry{}
	for _, de := range des {
		name := de.Name()
		if !opts.Hidden && strings.HasPrefix(name, ".") {
			continue
		}
		if !sc.isFolder(r, rel, de) {
			continue
		}
		entries = append(entries, Entry{Name: name, Path: filepath.Join(path, name)})
	}
	sortEntries(entries)
	return entries, nil
}

// isFolder reports whether de, in the folder rel of r, is a folder or a
// symlink that resolves to a folder inside the root.
func (sc scope) isFolder(r *os.Root, rel string, de fs.DirEntry) bool {
	if de.IsDir() {
		return true
	}
	if de.Type()&fs.ModeSymlink == 0 {
		return false
	}
	link := filepath.Join(rel, de.Name())
	targetRel, err := sc.follow(link, link)
	if err != nil {
		return false
	}
	info, err := r.Stat(targetRel)
	return err == nil && info.IsDir()
}

// classify wraps an error of the file system in the package's errors.
func classify(err error, path string) error {
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return fmt.Errorf("%w: %q", ErrNotFound, path)
	case errors.Is(err, fs.ErrPermission):
		return fmt.Errorf("%w: %q", ErrNotReadable, path)
	case errors.Is(err, syscall.ENOTDIR), errors.Is(err, syscall.ELOOP), errors.Is(err, syscall.ENAMETOOLONG):
		return fmt.Errorf("%w: %q: %w", ErrNotDirectory, path, err)
	default:
		return fmt.Errorf("fsbrowse: %q: %w", path, err)
	}
}

// classifyInRoot is classify for an error of an os.Root. The os.Root's escape
// error is unexported and carries no errno, so an error classify does not
// recognise and that carries no syscall.Errno is taken for an escape,
// ErrOutsideRoots; one with an errno, a real I/O error such as EIO, stays
// generic.
func classifyInRoot(err error, path string) error {
	var errno syscall.Errno
	if errors.As(err, &errno) || errors.Is(err, fs.ErrNotExist) || errors.Is(err, fs.ErrPermission) {
		return classify(err, path)
	}
	return fmt.Errorf("%w: %q: %w", ErrOutsideRoots, path, err)
}

// within reports whether path is root or lies below it; both are clean.
func within(root, path string) bool {
	if path == root {
		return true
	}
	prefix := root
	if !strings.HasSuffix(prefix, string(filepath.Separator)) {
		prefix += string(filepath.Separator)
	}
	return strings.HasPrefix(path, prefix)
}

// sortEntries sorts by name, case-insensitively, ties broken by the exact name.
func sortEntries(entries []Entry) {
	slices.SortFunc(entries, func(a, b Entry) int {
		if c := strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)); c != 0 {
			return c
		}
		return strings.Compare(a.Name, b.Name)
	})
}
