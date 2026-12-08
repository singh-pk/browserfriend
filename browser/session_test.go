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

	config := temporaryConfig(t)
	if err := recordSession(config, ""); err != nil || exists(config.SessionFile) {
		t.Errorf("an empty debugging address was recorded: %v", err)
	}

	const webSocket = "ws://127.0.0.1:9333/devtools/browser/x"
	if err := recordSession(config, webSocket); err != nil || readSession(config) != webSocket {
		t.Errorf("recorded %q: %v", readSession(config), err)
	}

	config.SessionFile = filepath.Join(filepath.Dir(config.SessionFile), "deleted", "browser-session")

	config.EnsureDir = func(folder string, permissions os.FileMode) error {
		if permissions != 0o700 {
			t.Errorf("folder asked for with %v", permissions)
		}

		return errors.New("the data was deleted")
	}
	if err := recordSession(config, webSocket); err == nil || exists(filepath.Dir(config.SessionFile)) {
		t.Errorf("session written into a refused folder: %v", err)
	}
}

// The session file's first line is the address; older records add a second line, which is ignored.
func TestReadSession(t *testing.T) {
	t.Parallel()

	config := temporaryConfig(t)
	if got := readSession(config); got != "" {
		t.Errorf("no file: %q", got)
	}

	webSocket := "ws://127.0.0.1:9333/devtools/browser/abc"
	for text, want := range map[string]string{webSocket + "\nauto\n": webSocket, webSocket + "\n": webSocket, webSocket: webSocket, "": "", "\n\n": ""} {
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
	sessionFile, profile := config.SessionFile, config.ProfileDir
	port := strconv.Itoa(fake.port)

	if Owned(config) {
		t.Error("unrecorded browser owned")
	}

	recordSession(config, fake.webSocket)

	if !Owned(config) {
		t.Error("recorded session not owned")
	}

	// A stale record does not count, but Chrome's own DevToolsActivePort in the profile does.
	os.WriteFile(sessionFile, []byte("ws://127.0.0.1:1/devtools/browser/old\n"), 0o600)

	if Owned(config) {
		t.Error("stale session record accepted")
	}

	os.MkdirAll(profile, 0o755)

	for text, want := range map[string]bool{
		port + "\n/devtools/browser/0b6c1f2e-1234\n": true,
		port + "\n/devtools/browser/other\n":         false,
		port + "\n":                                  false,
	} {
		os.WriteFile(filepath.Join(profile, "DevToolsActivePort"), []byte(text), 0o600)

		if Owned(config) != want {
			t.Errorf("DevToolsActivePort %q: owned %v, want %v", text, !want, want)
		}
	}

	// A browser that reports no debugging address is never ours.
	fake.set(func() { fake.webSocket = "" })

	if Owned(config) {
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

	if !Owned(config) {
		t.Error("the profile's own browser process refused")
	}

	fake.set(func() { fake.pid = holding.Process.Pid + 1 })

	if Owned(config) {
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
	configA.Name, configB.Name = "the browser for a", "the browser for b"
	recordSession(configA, fakeA.webSocket)
	recordSession(configB, fakeB.webSocket)

	if !Owned(configA) {
		t.Error("a does not own its browser")
	}

	if !Owned(configB) {
		t.Error("b does not own its browser")
	}

	other := configB

	other.Port = fakeA.port // b's session looking at a's port
	if Owned(other) {
		t.Error("b took a's browser for its own")
	}

	if err := Close(other); err == nil || !strings.Contains(err.Error(), "is not the browser for b") || fakeA.called("Browser.close") {
		t.Errorf("b closed a's browser: %v", err)
	}

	if err := Close(configB); err != nil || !fakeB.called("Browser.close") || fakeA.called("Browser.close") {
		t.Errorf("closing b: %v", err)
	}

	if readSession(configA) != fakeA.webSocket {
		t.Error("a's record changed")
	}
}
