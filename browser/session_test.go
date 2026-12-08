package browser

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"testing"
)

// The record is written in a private folder of its own making, and not where no folder can be made.
func TestRecordSession(t *testing.T) {
	t.Parallel()

	config := temporaryConfig(t)
	config.SessionFile = filepath.Join(filepath.Dir(config.SessionFile), "sessions", "a", "browser-session")

	const webSocket = "ws://127.0.0.1:9333/devtools/browser/x"
	if err := recordSession(config, webSocket); err != nil || readSession(config) != webSocket {
		t.Errorf("recorded %q: %v", readSession(config), err)
	}

	if info, err := os.Stat(filepath.Dir(config.SessionFile)); err != nil || runtime.GOOS != "windows" && info.Mode().Perm() != 0o700 {
		t.Errorf("folder not made private: %v", err)
	}

	blocker := filepath.Join(t.TempDir(), "file")
	os.WriteFile(blocker, nil, 0o600)

	config.SessionFile = filepath.Join(blocker, "browser-session") // its folder is a file
	if err := recordSession(config, webSocket); err == nil {
		t.Error("session written under a file")
	}
}

// The session file holds the address, around which space is ignored.
func TestReadSession(t *testing.T) {
	t.Parallel()

	config := temporaryConfig(t)
	if got := readSession(config); got != "" {
		t.Errorf("no file: %q", got)
	}

	webSocket := "ws://127.0.0.1:9333/devtools/browser/abc"
	for text, want := range map[string]string{webSocket + "\n": webSocket, webSocket: webSocket, "": "", "\n\n": ""} {
		os.WriteFile(config.SessionFile, []byte(text), 0o600)

		if got := readSession(config); got != want {
			t.Errorf("%q: %q, want %q", text, got, want)
		}
	}
}

func TestOwned(t *testing.T) {
	t.Parallel()
	fake := newFakeBrowser(t)
	config := fake.config(temporaryConfig(t))
	sessionFile := config.SessionFile

	if _, err := Owned(config); !errors.Is(err, ErrNotOwned) {
		t.Error("unrecorded browser owned")
	}

	recordSession(config, fake.webSocket)

	if _, err := Owned(config); err != nil {
		t.Error("recorded session not owned")
	}

	// A stale record does not count.
	os.WriteFile(sessionFile, []byte("ws://127.0.0.1:1/devtools/browser/old\n"), 0o600)

	if _, err := Owned(config); !errors.Is(err, ErrNotOwned) {
		t.Error("stale session record accepted")
	}

	// A browser that reports no debugging address is never ours.
	fake.set(func() { fake.webSocket = "" })

	if _, err := Owned(config); !errors.Is(err, ErrNotOpen) {
		t.Error("no websocket owned")
	}
}

// With no record, the browser on the port is the session's when its process is the one holding the
// profile; another browser process is not.
func TestOwnedByTheProfileHolder(t *testing.T) {
	t.Parallel()

	fake := newFakeBrowser(t)
	config := fake.config(temporaryConfig(t))
	holding := fakeHolder(t, config.ProfileDir)

	fake.set(func() { fake.pid = holding.Process.Pid })

	if _, err := Owned(config); err != nil {
		t.Error("the profile's own browser process refused")
	}

	fake.set(func() { fake.pid = holding.Process.Pid + 1 })

	if _, err := Owned(config); !errors.Is(err, ErrNotOwned) {
		t.Error("another browser process taken for the profile's")
	}
}

// browserPID is the browser's own process (not a renderer's), and 0 when the browser cannot be asked
// or names none.
func TestBrowserPID(t *testing.T) {
	t.Parallel()

	fake := newFakeBrowser(t)
	fake.set(func() { fake.pid = 4242 })

	if pid := browserPID(fake.webSocket); pid != 4242 {
		t.Errorf("pid %d", pid)
	}

	fake.set(func() { fake.refuse = "SystemInfo.getProcessInfo" })

	if pid := browserPID(fake.webSocket); pid != 0 {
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
	fakeA, fakeB := newFakeBrowser(t), newFakeBrowser(t)
	configA, configB := fakeA.config(temporaryConfig(t)), fakeB.config(temporaryConfig(t))
	recordSession(configA, fakeA.webSocket)
	recordSession(configB, fakeB.webSocket)

	if _, err := Owned(configA); err != nil {
		t.Error("a does not own its browser")
	}

	if _, err := Owned(configB); err != nil {
		t.Error("b does not own its browser")
	}

	other := configB

	other.Port = fakeA.port // b's session looking at a's port
	if _, err := Owned(other); !errors.Is(err, ErrNotOwned) {
		t.Error("b took a's browser for its own")
	}

	if err := Close(other); !errors.Is(err, ErrNotOwned) || fakeA.called("Browser.close") {
		t.Errorf("b closed a's browser: %v", err)
	}

	if err := Close(configB); err != nil || !fakeB.called("Browser.close") || fakeA.called("Browser.close") {
		t.Errorf("closing b: %v", err)
	}

	if readSession(configA) != fakeA.webSocket {
		t.Error("a's record changed")
	}
}
