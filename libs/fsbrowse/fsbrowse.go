// Package fsbrowse lists the subfolders of a folder, confined to a set of
// configured root folders.
//
// It is meant for a folder picker: a caller asks for a folder by its absolute
// path and gets its subfolders back, never a file, and never anything outside
// the roots. A path is matched against the roots lexically after cleaning
// (so "/root/a/../../etc" is outside), then its symlinks are resolved and the
// target must still lie inside the root; the folder is finally read through
// an os.Root on the resolved root, which refuses any escape a concurrent
// change could introduce. Symlinked folders, relative or absolute, are listed
// and followed while they stay inside their root; one pointing outside it, or
// nowhere, is not listed.
package fsbrowse

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

var (
	// ErrNotFound is returned for a path that does not exist.
	ErrNotFound = errors.New("no such folder")
	// ErrNotDirectory is returned for a path that is not a folder.
	ErrNotDirectory = errors.New("not a folder")
	// ErrOutsideRoots is returned for a relative path or one outside every
	// root, symlinks resolved.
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
	// Hidden includes the folders whose name starts with a dot.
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
	path = filepath.Clean(path)
	root, ok := b.rootOf(path)
	if !ok {
		return Listing{}, fmt.Errorf("%w: %q", ErrOutsideRoots, path)
	}
	realRoot, rel, err := resolveInside(root, path)
	if err != nil {
		return Listing{}, err
	}
	entries, err := readSubfolders(realRoot, rel, path, opts)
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

// resolveInside resolves the symlinks of root and path, checks the target of
// path still lies inside the target of root, and returns the resolved root and
// the path of the target relative to it, free of symlinks. Resolving first
// lets an absolute symlink that stays inside the root be followed, which an
// os.Root refuses.
func resolveInside(root, path string) (realRoot, rel string, err error) {
	realRoot, err = filepath.EvalSymlinks(root)
	if err != nil {
		return "", "", classify(err, root)
	}
	realPath, err := filepath.EvalSymlinks(path)
	if err != nil {
		return "", "", classify(err, path)
	}
	if !within(realRoot, realPath) {
		return "", "", fmt.Errorf("%w: %q leads to %q", ErrOutsideRoots, path, realPath)
	}
	rel, err = filepath.Rel(realRoot, realPath)
	if err != nil {
		return "", "", fmt.Errorf("%w: %q", ErrOutsideRoots, path)
	}
	return realRoot, rel, nil
}

// readSubfolders reads the folder rel of the resolved root realRoot through an
// os.Root, which refuses every escape a concurrent change could introduce, and
// returns its subfolders. path is the folder's absolute path as asked, the base
// of the entries' paths.
func readSubfolders(realRoot, rel, path string, opts Options) ([]Entry, error) {
	r, err := os.OpenRoot(realRoot)
	if err != nil {
		return nil, classify(err, realRoot)
	}
	defer func() { _ = r.Close() }()

	info, err := r.Stat(rel)
	if err != nil {
		return nil, classify(err, path)
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("%w: %q", ErrNotDirectory, path)
	}
	f, err := r.Open(rel)
	if err != nil {
		return nil, classify(err, path)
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
		if !isFolder(r, realRoot, rel, de) {
			continue
		}
		entries = append(entries, Entry{Name: name, Path: filepath.Join(path, name)})
	}
	sortEntries(entries)
	return entries, nil
}

// isFolder reports whether de, in the folder rel of r, is a folder or a
// symlink that resolves to a folder inside the root realRoot.
func isFolder(r *os.Root, realRoot, rel string, de fs.DirEntry) bool {
	if de.IsDir() {
		return true
	}
	if de.Type()&fs.ModeSymlink == 0 {
		return false
	}
	target, err := filepath.EvalSymlinks(filepath.Join(realRoot, rel, de.Name()))
	if err != nil || !within(realRoot, target) {
		return false
	}
	targetRel, err := filepath.Rel(realRoot, target)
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
	default:
		return fmt.Errorf("fsbrowse: %q: %w", path, err)
	}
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
