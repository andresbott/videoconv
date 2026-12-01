package fsbrowse

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"syscall"
	"testing"
)

// mkdirs creates each relative directory under base.
func mkdirs(t *testing.T, base string, dirs ...string) {
	t.Helper()
	for _, d := range dirs {
		if err := os.MkdirAll(filepath.Join(base, d), 0o750); err != nil {
			t.Fatal(err)
		}
	}
}

// symlink creates link pointing at target, skipping the test where the
// platform refuses symlinks.
func symlink(t *testing.T, target, link string) {
	t.Helper()
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("symlinks not available: %v", err)
	}
}

func newBrowser(t *testing.T, roots ...string) *Browser {
	t.Helper()
	b, err := New(Cfg{Roots: roots})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return b
}

func names(entries []Entry) []string {
	out := make([]string, 0, len(entries))
	for _, e := range entries {
		out = append(out, e.Name)
	}
	return out
}

func TestNewNormalizesRoots(t *testing.T) {
	base := t.TempDir()
	b := newBrowser(t, base+"/a/../", "", "  ", base, base+"/")
	if got, want := b.Roots(), []string{base}; !reflect.DeepEqual(got, want) {
		t.Errorf("Roots: got %v, want %v", got, want)
	}
}

func TestNewRefusesRelativeRoot(t *testing.T) {
	if _, err := New(Cfg{Roots: []string{"videos"}}); err == nil {
		t.Fatal("New accepted a relative root")
	}
}

func TestListSortsAndHidesDotFolders(t *testing.T) {
	root := t.TempDir()
	mkdirs(t, root, "beta", "Alpha", "gamma/inner", ".cache", "alpha2")
	if err := os.WriteFile(filepath.Join(root, "file.mkv"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	b := newBrowser(t, root)

	got, err := b.List(root, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"Alpha", "alpha2", "beta", "gamma"}; !reflect.DeepEqual(names(got.Entries), want) {
		t.Errorf("entries: got %v, want %v", names(got.Entries), want)
	}
	if got.Path != root || got.Parent != "" {
		t.Errorf("path %q parent %q: want %q and no parent at a root", got.Path, got.Parent, root)
	}
	if want := filepath.Join(root, "gamma"); got.Entries[3].Path != want {
		t.Errorf("entry path: got %q, want %q", got.Entries[3].Path, want)
	}

	hidden, err := b.List(root, Options{Hidden: true})
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{".cache", "Alpha", "alpha2", "beta", "gamma"}; !reflect.DeepEqual(names(hidden.Entries), want) {
		t.Errorf("entries with hidden: got %v, want %v", names(hidden.Entries), want)
	}
}

func TestListSubfolderHasParent(t *testing.T) {
	root := t.TempDir()
	mkdirs(t, root, "a/b/c")
	b := newBrowser(t, root)

	got, err := b.List(filepath.Join(root, "a", "b")+"/", Options{})
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(root, "a", "b"); got.Path != want {
		t.Errorf("path: got %q, want %q", got.Path, want)
	}
	if want := filepath.Join(root, "a"); got.Parent != want {
		t.Errorf("parent: got %q, want %q", got.Parent, want)
	}
	if want := []string{"c"}; !reflect.DeepEqual(names(got.Entries), want) {
		t.Errorf("entries: got %v, want %v", names(got.Entries), want)
	}
}

func TestListEmptyPathListsRoots(t *testing.T) {
	base := t.TempDir()
	mkdirs(t, base, "videos", "music")
	missing := filepath.Join(base, "missing")
	b := newBrowser(t, filepath.Join(base, "videos"), missing, filepath.Join(base, "music"))

	got, err := b.List("", Options{})
	if err != nil {
		t.Fatal(err)
	}
	want := []Entry{
		{Name: filepath.Join(base, "music"), Path: filepath.Join(base, "music")},
		{Name: filepath.Join(base, "videos"), Path: filepath.Join(base, "videos")},
	}
	if !reflect.DeepEqual(got.Entries, want) {
		t.Errorf("roots: got %v, want %v (the missing root skipped)", got.Entries, want)
	}
	if got.Path != "" || got.Parent != "" {
		t.Errorf("path %q parent %q: want both empty", got.Path, got.Parent)
	}
}

func TestListWithoutRootsIsEmpty(t *testing.T) {
	b := newBrowser(t)
	got, err := b.List("", Options{})
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Entries) != 0 {
		t.Errorf("entries: got %v, want none", got.Entries)
	}
	if _, err := b.List("/", Options{}); !errors.Is(err, ErrOutsideRoots) {
		t.Errorf("List(/): got %v, want ErrOutsideRoots", err)
	}
}

func TestListRefusals(t *testing.T) {
	base := t.TempDir()
	root := filepath.Join(base, "root")
	mkdirs(t, root, "inside")
	mkdirs(t, base, "outside")
	if err := os.WriteFile(filepath.Join(root, "file.txt"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	symlink(t, filepath.Join(base, "outside"), filepath.Join(root, "escape"))
	b := newBrowser(t, root)

	tests := []struct {
		name string
		path string
		want error
	}{
		{name: "missing", path: filepath.Join(root, "nope"), want: ErrNotFound},
		{name: "a file", path: filepath.Join(root, "file.txt"), want: ErrNotDirectory},
		{name: "outside", path: filepath.Join(base, "outside"), want: ErrOutsideRoots},
		{name: "a sibling sharing the prefix", path: root + "2", want: ErrOutsideRoots},
		{name: "dot-dot out of the root", path: root + "/inside/../../outside", want: ErrOutsideRoots},
		{name: "relative", path: "root/inside", want: ErrOutsideRoots},
		{name: "symlink escaping the root", path: filepath.Join(root, "escape"), want: ErrOutsideRoots},
		{name: "a NUL byte", path: root + "/a\x00b", want: ErrOutsideRoots},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := b.List(tc.path, Options{}); !errors.Is(err, tc.want) {
				t.Errorf("List(%q): got %v, want %v", tc.path, err, tc.want)
			}
		})
	}
}

func TestListFollowsSymlinksInsideTheRoot(t *testing.T) {
	base := t.TempDir()
	root := filepath.Join(base, "root")
	mkdirs(t, root, "real/sub")
	mkdirs(t, base, "outside")
	symlink(t, filepath.Join(root, "real"), filepath.Join(root, "link"))
	symlink(t, filepath.Join(base, "outside"), filepath.Join(root, "escape"))
	symlink(t, filepath.Join(root, "nowhere"), filepath.Join(root, "dangling"))
	b := newBrowser(t, root)

	got, err := b.List(root, Options{})
	if err != nil {
		t.Fatal(err)
	}
	// the escaping and the dangling link are not listed: they cannot be opened
	if want := []string{"link", "real"}; !reflect.DeepEqual(names(got.Entries), want) {
		t.Errorf("entries: got %v, want %v", names(got.Entries), want)
	}

	inside, err := b.List(filepath.Join(root, "link"), Options{})
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"sub"}; !reflect.DeepEqual(names(inside.Entries), want) {
		t.Errorf("entries through the link: got %v, want %v", names(inside.Entries), want)
	}
	if want := filepath.Join(root, "link"); inside.Path != want {
		t.Errorf("path: got %q, want the path as asked, %q", inside.Path, want)
	}
}

func TestListRootBehindASymlink(t *testing.T) {
	base := t.TempDir()
	mkdirs(t, base, "real/sub")
	symlink(t, filepath.Join(base, "real"), filepath.Join(base, "data"))
	b := newBrowser(t, filepath.Join(base, "data"))

	got, err := b.List(filepath.Join(base, "data", "sub"), Options{})
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(base, "data"); got.Parent != want {
		t.Errorf("parent: got %q, want %q", got.Parent, want)
	}
}

func TestListNestedRootsUseTheOutermost(t *testing.T) {
	base := t.TempDir()
	mkdirs(t, base, "a/b/c")
	b := newBrowser(t, filepath.Join(base, "a", "b"), base)

	got, err := b.List(filepath.Join(base, "a", "b"), Options{})
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(base, "a"); got.Parent != want {
		t.Errorf("parent: got %q, want %q, inside the outer root", got.Parent, want)
	}
}

func TestListRelativeSymlinkInsideTheRoot(t *testing.T) {
	root := t.TempDir()
	mkdirs(t, root, "real/sub")
	symlink(t, "real", filepath.Join(root, "rel"))
	b := newBrowser(t, root)

	got, err := b.List(filepath.Join(root, "rel"), Options{})
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"sub"}; !reflect.DeepEqual(names(got.Entries), want) {
		t.Errorf("entries: got %v, want %v", names(got.Entries), want)
	}
}

func TestListUnreadableFolder(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root reads every folder")
	}
	root := t.TempDir()
	mkdirs(t, root, "locked")
	locked := filepath.Join(root, "locked")
	if err := os.Chmod(locked, 0o000); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(locked, 0o600) })
	b := newBrowser(t, root)

	if _, err := b.List(locked, Options{}); !errors.Is(err, ErrNotReadable) {
		t.Errorf("List: got %v, want ErrNotReadable", err)
	}
}

func TestWithin(t *testing.T) {
	tests := []struct {
		root, path string
		want       bool
	}{
		{root: "/", path: "/etc", want: true},
		{root: "/", path: "/", want: true},
		{root: "/data", path: "/data", want: true},
		{root: "/data", path: "/data/x", want: true},
		{root: "/data", path: "/data2", want: false},
		{root: "/data", path: "/", want: false},
	}
	for _, tc := range tests {
		if got := within(tc.root, tc.path); got != tc.want {
			t.Errorf("within(%q, %q): got %v, want %v", tc.root, tc.path, got, tc.want)
		}
	}
}

func TestListPathsThatNameNoFolder(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "movie.mkv"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	symlink(t, "loop-b", filepath.Join(root, "loop-a"))
	symlink(t, "loop-a", filepath.Join(root, "loop-b"))
	b := newBrowser(t, root)

	tests := []struct {
		name string
		path string
	}{
		{name: "through a file", path: filepath.Join(root, "movie.mkv", "sub")},
		{name: "a symlink loop", path: filepath.Join(root, "loop-a")},
		{name: "through a symlink loop", path: filepath.Join(root, "loop-a", "sub")},
		{name: "a name too long", path: filepath.Join(root, strings.Repeat("n", 300))},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := b.List(tc.path, Options{}); !errors.Is(err, ErrNotDirectory) {
				t.Errorf("List(%q): got %v, want ErrNotDirectory", tc.path, err)
			}
		})
	}
}

// TestListOutsideTheRootsRevealsNothing checks that a path leaving the roots
// through a symlink gets the same answer whether its target exists or not, so
// the listing cannot probe the file system outside the roots.
func TestListOutsideTheRootsRevealsNothing(t *testing.T) {
	base := t.TempDir()
	root := filepath.Join(base, "root")
	mkdirs(t, root, "inside")
	mkdirs(t, base, "outside/exists")
	if err := os.WriteFile(filepath.Join(base, "outside", "file.txt"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	symlink(t, filepath.Join(base, "outside"), filepath.Join(root, "escape"))
	symlink(t, "../outside", filepath.Join(root, "escape-rel"))
	symlink(t, filepath.Join(base, "outside", "exists"), filepath.Join(root, "to-existing"))
	symlink(t, filepath.Join(base, "outside", "missing"), filepath.Join(root, "to-missing"))
	symlink(t, "/", filepath.Join(root, "inside", "slash"))
	b := newBrowser(t, root)

	pairs := []struct {
		name            string
		existing, other string
	}{
		{name: "below an escaping link", existing: "escape/exists", other: "escape/missing"},
		{name: "below a relative escaping link", existing: "escape-rel/exists", other: "escape-rel/missing"},
		{name: "a link to an outside target", existing: "to-existing", other: "to-missing"},
		{name: "through an outside file", existing: "escape/exists", other: "escape/file.txt/sub"},
		{name: "below a link to /", existing: "inside/slash" + base, other: "inside/slash" + base + "/missing"},
	}
	for _, tc := range pairs {
		t.Run(tc.name, func(t *testing.T) {
			for _, p := range []string{tc.existing, tc.other} {
				path := filepath.Join(root, p)
				if _, err := b.List(path, Options{}); !errors.Is(err, ErrOutsideRoots) {
					t.Errorf("List(%q): got %v, want ErrOutsideRoots", path, err)
				}
			}
		})
	}
}

func TestListLinkLeavingAndReenteringTheRoot(t *testing.T) {
	base := t.TempDir()
	root := filepath.Join(base, "root")
	mkdirs(t, root, "real/sub")
	symlink(t, filepath.Join(root, "real"), filepath.Join(base, "back"))
	symlink(t, filepath.Join(base, "back"), filepath.Join(root, "detour"))
	b := newBrowser(t, root)

	if _, err := b.List(filepath.Join(root, "detour"), Options{}); !errors.Is(err, ErrOutsideRoots) {
		t.Errorf("List through a detour: got %v, want ErrOutsideRoots", err)
	}
	got, err := b.List(root, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"real"}; !reflect.DeepEqual(names(got.Entries), want) {
		t.Errorf("entries: got %v, want %v, the detour is not listed", names(got.Entries), want)
	}
}

func TestListLinkWithDotDotThroughALink(t *testing.T) {
	root := t.TempDir()
	mkdirs(t, root, "a/deep/x", "a/target", "b")
	symlink(t, filepath.Join(root, "a", "deep"), filepath.Join(root, "b", "hop"))
	// "hop/.." is a/deep/.. = a, not b, as the kernel resolves it
	symlink(t, "hop/../target", filepath.Join(root, "b", "via"))
	b := newBrowser(t, root)

	if _, err := b.List(filepath.Join(root, "b", "via"), Options{}); err != nil {
		t.Errorf("List through hop/..: got %v, want the listing of a/target", err)
	}
}

func TestListAbsoluteLinkThroughTheConfiguredRoot(t *testing.T) {
	base := t.TempDir()
	mkdirs(t, base, "real/movies/sub")
	data := filepath.Join(base, "data")
	symlink(t, filepath.Join(base, "real"), data)
	// the link names the root as configured, itself a symlink
	symlink(t, filepath.Join(data, "movies"), filepath.Join(base, "real", "latest"))
	b := newBrowser(t, data)

	got, err := b.List(filepath.Join(data, "latest"), Options{})
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"sub"}; !reflect.DeepEqual(names(got.Entries), want) {
		t.Errorf("entries: got %v, want %v", names(got.Entries), want)
	}
	root, err := b.List(data, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"latest", "movies"}; !reflect.DeepEqual(names(root.Entries), want) {
		t.Errorf("root entries: got %v, want %v", names(root.Entries), want)
	}
}

func TestClassifyInRoot(t *testing.T) {
	pathErr := func(err error) error { return &fs.PathError{Op: "openat", Path: "x", Err: err} }
	tests := []struct {
		name    string
		err     error
		want    error
		generic bool
	}{
		{name: "an escape without an errno", err: pathErr(errors.New("path escapes from parent")), want: ErrOutsideRoots},
		{name: "an I/O error", err: pathErr(syscall.EIO), generic: true},
		{name: "missing", err: pathErr(syscall.ENOENT), want: ErrNotFound},
		{name: "permission", err: pathErr(syscall.EACCES), want: ErrNotReadable},
		{name: "not a folder", err: pathErr(syscall.ENOTDIR), want: ErrNotDirectory},
	}
	sentinels := []error{ErrNotFound, ErrNotDirectory, ErrOutsideRoots, ErrNotReadable}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := classifyInRoot(tc.err, "/root/x")
			if tc.generic {
				for _, s := range sentinels {
					if errors.Is(got, s) {
						t.Fatalf("classifyInRoot: got %v, want a generic error", got)
					}
				}
				if !errors.Is(got, tc.err) {
					t.Errorf("classifyInRoot: got %v, want it to wrap %v", got, tc.err)
				}
				return
			}
			if !errors.Is(got, tc.want) {
				t.Errorf("classifyInRoot: got %v, want %v", got, tc.want)
			}
		})
	}
}
