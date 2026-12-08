package safefile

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

	directory := filepath.Join(t.TempDir(), "a", "b")
	if err := MkdirAll(directory, 0o700); err != nil {
		t.Fatal(err)
	}

	if info, err := os.Stat(directory); err != nil || !info.IsDir() || runtime.GOOS != "windows" && info.Mode().Perm() != 0o700 {
		t.Errorf("made %v, %v", info, err)
	}

	for _, relative := range []string{"", "relative/dir"} {
		if err := MkdirAll(relative, 0o700); err == nil || !strings.Contains(err.Error(), "not an absolute path") {
			t.Errorf("MkdirAll(%q) = %v", relative, err)
		}
	}

	if _, err := os.Stat("relative"); err == nil {
		t.Error("a folder was made in the working directory")
	}
}

// The file replaces an older one whole, a private write narrows its mode, a public one keeps it, and
// no temporary file is left behind.
func TestWrite(t *testing.T) {
	t.Parallel()

	file := filepath.Join(t.TempDir(), "x.json")
	if err := os.WriteFile(file, []byte("older and longer"), 0o644); err != nil {
		t.Fatal(err)
	}

	mode := func(want os.FileMode, when string) {
		t.Helper()

		if info, _ := os.Stat(file); runtime.GOOS != "windows" && info.Mode().Perm() != want {
			t.Errorf("mode %v %s, want %v", info.Mode().Perm(), when, want)
		}
	}

	if err := Write(file, []byte("new"), 0o644); err != nil {
		t.Fatal(err)
	}

	mode(0o644, "after a public write")

	if err := Write(file, []byte("new"), 0o600); err != nil {
		t.Fatal(err)
	}

	if contents, _ := os.ReadFile(file); string(contents) != "new" {
		t.Errorf("file = %q", contents)
	}

	mode(0o600, "after a private write")

	if err := Write(file, []byte("public"), 0o644); err != nil {
		t.Fatal(err)
	}

	mode(0o600, "after a public write to a private file")

	if left, _ := filepath.Glob(file + ".*.tmp"); len(left) != 0 {
		t.Errorf("temporary files left: %v", left)
	}

	if err := Write(filepath.Join(t.TempDir(), "missing", "x"), nil, 0o600); err == nil {
		t.Error("wrote into a missing folder")
	}
}

// A new file's mode is the permissions asked for less the umask (here at least 022, the usual one), as os.WriteFile's is.
func TestWriteNewFileUmask(t *testing.T) {
	t.Parallel()
	directory := t.TempDir()

	want, atomic := filepath.Join(directory, "want"), filepath.Join(directory, "atomic")
	if err := os.WriteFile(want, nil, 0o666); err != nil {
		t.Fatal(err)
	}

	if err := Write(atomic, nil, 0o666); err != nil {
		t.Fatal(err)
	}

	wantInfo, _ := os.Stat(want)

	atomicInfo, _ := os.Stat(atomic)
	if wantInfo.Mode().Perm() != atomicInfo.Mode().Perm() {
		t.Errorf("mode %v, os.WriteFile gives %v", atomicInfo.Mode().Perm(), wantInfo.Mode().Perm())
	}
}

// Writing a link replaces the file it points to and keeps the link.
func TestWriteThroughLink(t *testing.T) {
	t.Parallel()

	if runtime.GOOS == "windows" {
		t.Skip("symlinks need privileges on Windows")
	}

	directory := t.TempDir()

	real, link := filepath.Join(directory, "real"), filepath.Join(directory, "link")
	if err := os.WriteFile(real, []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}

	if err := Write(link, []byte("new"), 0o644); err != nil {
		t.Fatal(err)
	}

	if info, err := os.Lstat(link); err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Errorf("the link was replaced: %v, %v", info, err)
	}

	if contents, _ := os.ReadFile(real); string(contents) != "new" {
		t.Errorf("the linked file = %q", contents)
	}
}

// Writers of one file at once never mix their contents or trip over each other's temporary file.
func TestWriteConcurrently(t *testing.T) {
	t.Parallel()
	file := filepath.Join(t.TempDir(), "x")
	contents := []string{strings.Repeat("a", 1<<20), strings.Repeat("b", 1<<10)}

	var writers sync.WaitGroup
	for i := range 8 {
		writers.Go(func() {
			if err := Write(file, []byte(contents[i%2]), 0o644); err != nil {
				t.Error(err)
			}
		})
	}

	writers.Wait()

	if written, _ := os.ReadFile(file); string(written) != contents[0] && string(written) != contents[1] {
		t.Errorf("the file mixes the writes (%d bytes)", len(written))
	}
}
