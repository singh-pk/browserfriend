package fileutil

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
)

func TestMkdirAll(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "a", "b")
	if err := MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if fi, err := os.Stat(dir); err != nil || !fi.IsDir() || runtime.GOOS != "windows" && fi.Mode().Perm() != 0o700 {
		t.Errorf("made %v, %v", fi, err)
	}
	for _, rel := range []string{"", "relative/dir"} {
		if err := MkdirAll(rel, 0o700); err == nil || !strings.Contains(err.Error(), "not an absolute path") {
			t.Errorf("MkdirAll(%q) = %v", rel, err)
		}
	}
	if _, err := os.Stat("relative"); err == nil {
		t.Error("a folder was made in the working directory")
	}
}

// The file replaces an older one whole, a private write narrows its mode, a public one keeps it, and
// no temporary file is left behind.
func TestWriteAtomic(t *testing.T) {
	t.Parallel()
	f := filepath.Join(t.TempDir(), "x.json")
	if err := os.WriteFile(f, []byte("older and longer"), 0o644); err != nil {
		t.Fatal(err)
	}
	mode := func(want os.FileMode, when string) {
		t.Helper()
		if fi, _ := os.Stat(f); runtime.GOOS != "windows" && fi.Mode().Perm() != want {
			t.Errorf("mode %v %s, want %v", fi.Mode().Perm(), when, want)
		}
	}
	if err := WriteAtomic(f, []byte("new"), 0o644); err != nil {
		t.Fatal(err)
	}
	mode(0o644, "after a public write")
	if err := WriteAtomic(f, []byte("new"), 0o600); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(f); string(b) != "new" {
		t.Errorf("file = %q", b)
	}
	mode(0o600, "after a private write")
	if err := WriteAtomic(f, []byte("public"), 0o644); err != nil {
		t.Fatal(err)
	}
	mode(0o600, "after a public write to a private file")
	if m, _ := filepath.Glob(f + ".*.tmp"); len(m) != 0 {
		t.Errorf("temporary files left: %v", m)
	}
	if err := WriteAtomic(filepath.Join(t.TempDir(), "missing", "x"), nil, 0o600); err == nil {
		t.Error("wrote into a missing folder")
	}
}

// A new file's mode is perm less the umask (here at least 022, the usual one), as os.WriteFile's is.
func TestWriteAtomicNewFileUmask(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	want, atomic := filepath.Join(dir, "want"), filepath.Join(dir, "atomic")
	if err := os.WriteFile(want, nil, 0o666); err != nil {
		t.Fatal(err)
	}
	if err := WriteAtomic(atomic, nil, 0o666); err != nil {
		t.Fatal(err)
	}
	w, _ := os.Stat(want)
	a, _ := os.Stat(atomic)
	if w.Mode().Perm() != a.Mode().Perm() {
		t.Errorf("mode %v, os.WriteFile gives %v", a.Mode().Perm(), w.Mode().Perm())
	}
}

// Writing a link replaces the file it points to and keeps the link.
func TestWriteAtomicThroughLink(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("symlinks need privileges on Windows")
	}
	dir := t.TempDir()
	real, link := filepath.Join(dir, "real"), filepath.Join(dir, "link")
	if err := os.WriteFile(real, []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	if err := WriteAtomic(link, []byte("new"), 0o644); err != nil {
		t.Fatal(err)
	}
	if fi, err := os.Lstat(link); err != nil || fi.Mode()&os.ModeSymlink == 0 {
		t.Errorf("the link was replaced: %v, %v", fi, err)
	}
	if b, _ := os.ReadFile(real); string(b) != "new" {
		t.Errorf("the linked file = %q", b)
	}
}

// Writers of one file at once never mix their contents or trip over each other's temporary file.
func TestWriteAtomicConcurrently(t *testing.T) {
	t.Parallel()
	f := filepath.Join(t.TempDir(), "x")
	contents := []string{strings.Repeat("a", 1<<20), strings.Repeat("b", 1<<10)}
	var wg sync.WaitGroup
	for i := range 8 {
		wg.Go(func() {
			if err := WriteAtomic(f, []byte(contents[i%2]), 0o644); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if b, _ := os.ReadFile(f); string(b) != contents[0] && string(b) != contents[1] {
		t.Errorf("the file mixes the writes (%d bytes)", len(b))
	}
}
