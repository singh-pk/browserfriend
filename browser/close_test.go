package browser

import (
	"errors"
	"os"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"
)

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

	recordSession(c, f.ws)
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

// Close refuses a browser on the port that the session never recorded, with a message for the person,
// and one that names no debugging address.
func TestCloseRefusesAnother(t *testing.T) {
	t.Parallel()
	f := newFakeBrowser(t)
	c := f.config(tempConfig(t))
	if err := Close(c); err == nil || !strings.HasPrefix(err.Error(), "the browser on "+URL(c)+" is not the test browser") || f.closed.Load() {
		t.Errorf("close of another browser: %v", err)
	}
	recordSession(c, f.ws)
	f.set(func() { f.ws = "" })
	if err := Close(c); err == nil || !strings.Contains(err.Error(), "is not the test browser") || f.called("Browser.close") {
		t.Errorf("close of a browser with no debugging address: %v", err)
	}
}

// Close needs no SavePort: it closes the session's browser with the settings it has.
func TestCloseWithoutSavePort(t *testing.T) {
	t.Parallel()
	f := newFakeBrowser(t)
	c := f.config(tempConfig(t))
	recordSession(c, f.ws)
	c.SavePort = nil
	if err := Close(c); err != nil || !f.called("Browser.close") {
		t.Errorf("close: %v", err)
	}
}

// Close with an incomplete Config touches nothing, even a browser the session file names.
func TestCloseIncompleteConfig(t *testing.T) {
	t.Parallel()
	f := newFakeBrowser(t)
	c := f.config(tempConfig(t))
	recordSession(c, f.ws)
	c.SessionFile = "browser-session"
	if err := Close(c); !errors.Is(err, ErrBadConfig) || len(f.methodsCalled()) != 0 {
		t.Errorf("close: %v, calls %v", err, f.methodsCalled())
	}
}

// A browser that holds the profile but does not answer is ended, not reported closed while it runs.
func TestCloseStopsAHungBrowser(t *testing.T) {
	t.Parallel()
	c := quietConfig(t)
	h := fakeHolder(t, c.ProfileDir)
	if err := Close(c); err != nil {
		t.Fatal(err)
	}
	if !waitFor(2*time.Second, func() bool { return !alive(t, h.Process.Pid) }) {
		t.Error("the hung browser still runs")
	}
	if _, st := holder(c.ProfileDir); st != noHolder {
		t.Error("the profile is still held")
	}
}

// A hung browser whose lock names the computer's old host name (macOS renames it with the network) is
// still this profile's browser: it is ended, not reported closed or refused.
func TestCloseStopsAHungBrowserAfterARename(t *testing.T) {
	t.Parallel()
	c := quietConfig(t)
	h := fakeProcess(t, c.ProfileDir)
	helper := fakeProcess(t, c.ProfileDir, "--type=renderer")
	lockLink(t, c.ProfileDir, "old-host-name-"+strconv.Itoa(h.Process.Pid))
	if err := Close(c); err != nil {
		t.Fatal(err)
	}
	if alive(t, h.Process.Pid) || alive(t, helper.Process.Pid) {
		t.Error("a process is left on the profile")
	}
}

// A browser that answers but does not close when asked is ended as a process when it holds the
// profile, and reported when nothing does.
func TestCloseEndsOneThatWillNotClose(t *testing.T) {
	t.Parallel()
	t.Run("holds the profile", func(t *testing.T) {
		t.Parallel()
		f := newFakeBrowser(t)
		f.set(func() { f.hung = true })
		c := f.config(tempConfig(t))
		recordSession(c, f.ws)
		h := fakeHolder(t, c.ProfileDir)
		if err := Close(c); err != nil {
			t.Fatal(err)
		}
		if !f.called("Browser.close") {
			t.Error("not asked to close first")
		}
		if alive(t, h.Process.Pid) {
			t.Error("the browser still runs")
		}
	})
	t.Run("holds nothing", func(t *testing.T) {
		t.Parallel()
		f := newFakeBrowser(t)
		f.set(func() { f.hung = true })
		c := f.config(tempConfig(t))
		recordSession(c, f.ws)
		if err := Close(c); err == nil || err.Error() != "the test browser did not close: close its window and try again" {
			t.Fatalf("got %v", err)
		}
	})
}

// Helpers a gone browser left on the profile are ended; helpers on another profile, or on one inside
// this folder, are not.
func TestCloseEndsLeftHelpers(t *testing.T) {
	t.Parallel()
	c := quietConfig(t)
	helper := fakeProcess(t, c.ProfileDir, "--type=renderer")
	other := fakeProcess(t, c.ProfileDir+" 2", "--type=renderer")
	inner := waiting(t, ":", "--type=renderer", "--user-data-dir="+c.ProfileDir+"/inner")
	if err := Close(c); err != nil {
		t.Fatal(err)
	}
	if alive(t, helper.Process.Pid) {
		t.Error("the left helper still runs")
	}
	if !alive(t, other.Process.Pid) {
		t.Error("a helper on another profile was ended")
	}
	if !alive(t, inner.Process.Pid) {
		t.Error("a helper on a profile inside this folder was ended")
	}
}

// A browser starting on the profile (before it takes the lock) and its first helpers are left alone.
func TestCloseLeavesAStartingBrowser(t *testing.T) {
	t.Parallel()
	c := quietConfig(t)
	starting := fakeProcess(t, c.ProfileDir)
	zygote := fakeProcess(t, c.ProfileDir, "--type=zygote")
	if err := Close(c); err != nil {
		t.Fatal(err)
	}
	if !alive(t, starting.Process.Pid) || !alive(t, zygote.Process.Pid) {
		t.Error("a starting browser was broken")
	}
}

// A profile whose lock names a live process that was not started on it cannot be checked: Close says
// so instead of reporting it closed, and ends nothing on it.
func TestCloseRefusesAnUncheckableHolder(t *testing.T) {
	t.Parallel()
	c := quietConfig(t)
	other := waiting(t, ":")
	helper := fakeProcess(t, c.ProfileDir, "--type=renderer")
	lockTo(t, c.ProfileDir, other.Process.Pid)
	if err := Close(c); err == nil || !strings.Contains(err.Error(), "does not answer") {
		t.Fatalf("got %v", err)
	}
	if !alive(t, other.Process.Pid) || !alive(t, helper.Process.Pid) {
		t.Error("a process was ended")
	}
}

// With nothing answering on the port, a profile is in use while a live process holds Chrome's
// SingletonLock, or while the lock names no process it can read, or while a lockfile cannot be removed
// (Chrome on Windows): Close says so. A lock left by a process that is gone, or none, is closed already.
func TestCloseWithAProfileLock(t *testing.T) {
	t.Parallel()
	const refused = "the test browser does not answer: quit it and try again"
	for _, c := range []struct {
		name   string
		lock   func(t *testing.T, dir string)
		refuse bool
	}{
		{"no lock", func(*testing.T, string) {}, false},
		{"a lock left by a process that is gone", func(t *testing.T, dir string) { lockLink(t, dir, "myhost-2147483646") }, false},
		{"a lock naming a live process", func(t *testing.T, dir string) { lockLink(t, dir, "myhost-"+strconv.Itoa(os.Getpid())) }, true},
		{"a lock naming no process", func(t *testing.T, dir string) { lockLink(t, dir, "myhost-abc") }, true},
		{"a lock naming pid 0", func(t *testing.T, dir string) { lockLink(t, dir, "myhost-0") }, true},
		{"a lock with no pid", func(t *testing.T, dir string) { lockLink(t, dir, "myhost") }, true},
		{"a lockfile that cannot be removed", holdLockfile, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			if runtime.GOOS == "windows" && strings.Contains(c.name, "a lock ") {
				t.Skip("Chrome on Windows holds a lockfile, not a SingletonLock link")
			}
			cfg := quietConfig(t)
			os.MkdirAll(cfg.ProfileDir, 0o700)
			c.lock(t, cfg.ProfileDir)
			err := Close(cfg)
			if c.refuse && (err == nil || err.Error() != refused) || !c.refuse && err != nil {
				t.Errorf("got %v, refused %v", err, c.refuse)
			}
		})
	}
}
