package browser

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// An empty address is never recorded, and the record is not written into a folder EnsureDir refuses
// to make (its data was deleted).
func TestRecordSession(t *testing.T) {
	t.Parallel()
	c := tempConfig(t)
	if err := recordSession(c, ""); err != nil || exists(c.SessionFile) {
		t.Errorf("an empty debugging address was recorded: %v", err)
	}
	const ws = "ws://127.0.0.1:9333/devtools/browser/x"
	if err := recordSession(c, ws); err != nil || readSession(c) != ws {
		t.Errorf("recorded %q: %v", readSession(c), err)
	}

	c.SessionFile = filepath.Join(filepath.Dir(c.SessionFile), "deleted", "browser-session")
	c.EnsureDir = func(dir string, perm os.FileMode) error {
		if perm != 0o700 {
			t.Errorf("folder asked for with %v", perm)
		}
		return errors.New("the data was deleted")
	}
	if err := recordSession(c, ws); err == nil || exists(filepath.Dir(c.SessionFile)) {
		t.Errorf("session written into a refused folder: %v", err)
	}
}

// The session file's first line is the address; older records add a second line, which is ignored.
func TestReadSession(t *testing.T) {
	t.Parallel()
	c := tempConfig(t)
	if got := readSession(c); got != "" {
		t.Errorf("no file: %q", got)
	}
	ws := "ws://127.0.0.1:9333/devtools/browser/abc"
	for text, want := range map[string]string{ws + "\nauto\n": ws, ws + "\n": ws, ws: ws, "": "", "\n\n": ""} {
		os.WriteFile(c.SessionFile, []byte(text), 0o600)
		if got := readSession(c); got != want {
			t.Errorf("%q: %q, want %q", text, got, want)
		}
	}
}

func TestOwned(t *testing.T) {
	t.Parallel()
	f := newFakeBrowser(t)
	c := f.config(tempConfig(t))
	sess, dir := c.SessionFile, c.ProfileDir
	port := strconv.Itoa(f.port)

	if Owned(c) {
		t.Error("unrecorded browser owned")
	}
	recordSession(c, f.ws)
	if !Owned(c) {
		t.Error("recorded session not owned")
	}

	// A stale record does not count, but Chrome's own DevToolsActivePort in the profile does.
	os.WriteFile(sess, []byte("ws://127.0.0.1:1/devtools/browser/old\n"), 0o600)
	if Owned(c) {
		t.Error("stale session record accepted")
	}
	os.MkdirAll(dir, 0o755)
	for text, want := range map[string]bool{
		port + "\n/devtools/browser/0b6c1f2e-1234\n": true,
		port + "\n/devtools/browser/other\n":         false,
		port + "\n":                                  false,
	} {
		os.WriteFile(filepath.Join(dir, "DevToolsActivePort"), []byte(text), 0o600)
		if Owned(c) != want {
			t.Errorf("DevToolsActivePort %q: owned %v, want %v", text, !want, want)
		}
	}

	// A browser that reports no debugging address is never ours.
	f.set(func() { f.ws = "" })
	if Owned(c) {
		t.Error("no websocket owned")
	}
}

// With no record, the browser on the port is the session's when its process is the one holding the
// profile; another browser process is not.
func TestOwnedByTheProfileHolder(t *testing.T) {
	t.Parallel()
	f := newFakeBrowser(t)
	c := f.config(tempConfig(t))
	h := fakeHolder(t, c.ProfileDir)
	f.set(func() { f.pid = h.Process.Pid })
	if !Owned(c) {
		t.Error("the profile's own browser process refused")
	}
	f.set(func() { f.pid = h.Process.Pid + 1 })
	if Owned(c) {
		t.Error("another browser process taken for the profile's")
	}
}

// browserPID is the browser's own process (not a renderer's), and 0 when the browser cannot be asked
// or names none.
func TestBrowserPID(t *testing.T) {
	t.Parallel()
	f := newFakeBrowser(t)
	f.set(func() { f.pid = 4242 })
	if pid := browserPID(f.ws); pid != 4242 {
		t.Errorf("pid %d", pid)
	}
	f.set(func() { f.refuse = "SystemInfo.getProcessInfo" })
	if pid := browserPID(f.ws); pid != 0 {
		t.Errorf("refused: pid %d", pid)
	}
	if pid := browserPID("ws://127.0.0.1:" + strconv.Itoa(closedPort(t)) + "/devtools/browser/x"); pid != 0 {
		t.Errorf("unreachable: pid %d", pid)
	}
}

// Sessions side by side: each knows only its own browser. A browser recorded by one session is
// someone else's to another, even on the same port.
func TestSessionsSideBySide(t *testing.T) {
	t.Parallel()
	fa, fb := newFakeBrowser(t), newFakeBrowser(t)
	a, b := fa.config(tempConfig(t)), fb.config(tempConfig(t))
	a.Name, b.Name = "the browser for a", "the browser for b"
	recordSession(a, fa.ws)
	recordSession(b, fb.ws)
	if !Owned(a) {
		t.Error("a does not own its browser")
	}
	if !Owned(b) {
		t.Error("b does not own its browser")
	}

	other := b
	other.Port = fa.port // b's session looking at a's port
	if Owned(other) {
		t.Error("b took a's browser for its own")
	}
	if err := Close(other); err == nil || !strings.Contains(err.Error(), "is not the browser for b") || fa.called("Browser.close") {
		t.Errorf("b closed a's browser: %v", err)
	}
	if err := Close(b); err != nil || !fb.called("Browser.close") || fa.called("Browser.close") {
		t.Errorf("closing b: %v", err)
	}
	if readSession(a) != fa.ws {
		t.Error("a's record changed")
	}
}
