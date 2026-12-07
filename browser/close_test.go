package browser

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"testing"
)

func (f *fakeBrowser) called(method string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Contains(f.methods, method)
}

// Close refuses a browser the session did not open (it is never sent Browser.close), closes its own
// one and returns once the port stops answering, and treats a closed browser as done.
func TestClose(t *testing.T) {
	t.Parallel()
	f := newFakeBrowser(t)
	c := f.config(tempConfig(t))

	if err := Close(c); err == nil || f.called("Browser.close") {
		t.Fatalf("closed a browser it did not open: %v", err)
	}
	if !IsRunning(c).Running {
		t.Fatal("the other browser stopped")
	}

	recordSession(c, f.ws, false)
	if err := Close(c); err != nil {
		t.Fatal(err)
	}
	if !f.called("Browser.close") || IsRunning(c).Running {
		t.Fatal("own browser not closed")
	}
	if err := Close(c); err != nil {
		t.Errorf("an already closed browser: %v", err)
	}
}

// A profile is in use while a live process holds Chrome's SingletonLock, or while the lock names no
// process it can read; a lock left by a process that is gone, or none at all, is not.
func TestProfileInUse(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("Chrome on Windows holds a lockfile, not a SingletonLock link")
	}
	dir := t.TempDir()
	if ProfileInUse(dir) {
		t.Fatal("no lock")
	}
	lock := filepath.Join(dir, "SingletonLock")
	if err := os.Symlink("myhost-"+strconv.Itoa(os.Getpid()), lock); err != nil {
		t.Skip("no symlinks here:", err)
	}
	if !ProfileInUse(dir) {
		t.Error("a live process holds the lock")
	}
	os.Remove(lock)
	os.Symlink("myhost-2147483646", lock)
	if ProfileInUse(dir) {
		t.Error("a lock from a process that is gone")
	}
	for _, target := range []string{"myhost-abc", "myhost-0", "myhost"} {
		os.Remove(lock)
		os.Symlink(target, lock)
		if !ProfileInUse(dir) {
			t.Errorf("a lock naming no readable process (%q) counts as free", target)
		}
	}
}
