package browser

import (
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
)

// The launch must look like a person opening their browser: none of the flags test tools add.
func TestLaunchArgsHaveNoAutomationFlags(t *testing.T) {
	t.Parallel()
	args := LaunchArgs(Config{Port: 9333, ProfileDir: "/tmp/a-profile"})
	banned := []string{
		"--enable-automation", "--headless", "--disable-blink-features", "--remote-allow-origins",
		"--disable-extensions", "--disable-popup-blocking", "--disable-default-apps", "--test-type", "--use-mock-keychain", "--password-store=basic",
		"--no-sandbox", "--disable-web-security", "--auto-open-devtools-for-tabs", "--remote-debugging-pipe",
	}
	for _, a := range args {
		for _, b := range banned {
			if strings.HasPrefix(a, b) {
				t.Errorf("launch flag %q looks like automation", a)
			}
		}
	}
	joined := strings.Join(args, " ")
	// --no-startup-window: the browser opens no window of its own, so starting it takes nobody's focus.
	for _, want := range []string{"--remote-debugging-address=127.0.0.1", "--remote-debugging-port=9333", "--user-data-dir=/tmp/a-profile", "--no-startup-window", "--disable-backgrounding-occluded-windows", "--disable-renderer-backgrounding"} {
		if !strings.Contains(joined, want) {
			t.Errorf("missing %q in %v", want, args)
		}
	}
}

func TestURL(t *testing.T) {
	t.Parallel()
	if got := URL(Config{Port: 9333}); got != "http://127.0.0.1:9333" {
		t.Errorf("URL %s", got)
	}
}

// Find takes the configured executable when it exists, else the first installed one of the kind asked
// for; every kind has install locations on every system.
func TestFind(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	exe := filepath.Join(dir, "chrome")
	os.WriteFile(exe, []byte("#!/bin/sh\n"), 0o755)
	if got := Find(Config{Executable: exe, Browser: "chrome"}); got != exe {
		t.Errorf("an existing configured executable wins: %q", got)
	}
	if got := Find(Config{Executable: filepath.Join(dir, "missing"), Browser: "no-such-browser"}); got != "" {
		t.Errorf("unknown browser with a missing executable: %q", got)
	}
	for _, name := range []string{"chrome", "edge", "brave", "chromium"} {
		if _, ok := candidates()[name]; !ok {
			t.Errorf("no install locations for %s", name)
		}
	}
	// With nothing configured, the installed browser found is one of chrome's install locations.
	if got := Find(Config{}); got != "" && !strings.Contains(strings.Join(candidates()["chrome"], "\n"), got) {
		t.Errorf("found %q, not an install location of chrome", got)
	}
}

func TestIsRunning(t *testing.T) {
	t.Parallel()
	f := newFakeBrowser(t)
	c := f.config(Config{})
	if r := IsRunning(c); !r.Running || r.Version != "Chrome/142.0.0.0" || r.ws != f.ws || WebSocketURL(c) != f.ws {
		t.Errorf("running browser: %+v", r)
	}
	f.set(func() { f.status = 500 })
	if IsRunning(c).Running {
		t.Error("a 500 is not a browser")
	}
	gone := Config{Port: closedPort(t)}
	if r := IsRunning(gone); r.Running || WebSocketURL(gone) != "" {
		t.Errorf("nothing on the port: %+v", r)
	}
}

func TestReadDevToolsURL(t *testing.T) {
	t.Parallel()
	r := io.NopCloser(strings.NewReader("[1:2] some warning\nDevTools listening on ws://127.0.0.1:4242/devtools/browser/abc \nmore\n"))
	if ws := <-ReadDevToolsURL(r); ws != "ws://127.0.0.1:4242/devtools/browser/abc" {
		t.Errorf("ws %q", ws)
	}
	if ws, ok := <-ReadDevToolsURL(io.NopCloser(strings.NewReader("crashed\n"))); ok {
		t.Errorf("a stream without the line gave %q", ws)
	}
}

// A browser counts as on the session's port only at 127.0.0.1 on exactly that port.
func TestOnPort(t *testing.T) {
	t.Parallel()
	for ws, want := range map[string]bool{
		"ws://127.0.0.1:9333/devtools/browser/x":  true,
		"ws://[::1]:9333/devtools/browser/x":      false,
		"ws://localhost:9333/devtools/browser/x":  false,
		"ws://127.0.0.1:93330/devtools/browser/x": false,
		"::": false,
	} {
		if onPort(ws, 9333) != want {
			t.Errorf("onPort(%s, 9333) != %v", ws, want)
		}
	}
}

func TestEnsureWithoutLaunching(t *testing.T) {
	t.Parallel()
	f := newFakeBrowser(t)
	c := f.config(tempConfig(t))
	saved := 0
	c.SavePort = func(port int) error { saved = port; return nil }

	// Someone else's browser on the port is left alone: Ensure would move to another port, and with no
	// browser installed it stops before changing anything.
	if _, err := Ensure(c); err == nil || err.Error() != "could not find no-such-browser: set the browser's executable in settings" || f.called("Target.createTarget") {
		t.Errorf("Ensure beside someone else's browser: %v", err)
	}
	if saved != 0 {
		t.Errorf("port moved although nothing could be launched: %v", saved)
	}

	recordSession(c, f.ws)
	if ws, err := Ensure(c); err != nil || ws != f.ws {
		t.Errorf("Ensure: %q %v", ws, err)
	}

	gone := c
	gone.Port = closedPort(t)
	if _, err := Ensure(gone); err == nil || !strings.Contains(err.Error(), "could not find") {
		t.Errorf("Ensure with no browser: %v", err)
	}
	if exists(c.ProfileDir) {
		t.Error("profile directory made although nothing was started")
	}
}

// Ensure launches the browser, takes its address from stderr (even when the process is gone by the
// time it is read) and records it, so ownedWS recognises this launch. It opens no tab. The profile and
// the session file's folder are made private (0700).
func TestEnsureLaunches(t *testing.T) {
	t.Parallel()
	f := unstartedFakeBrowser(t)
	c := tempConfig(t)
	c.SessionFile = filepath.Join(filepath.Dir(c.SessionFile), "sessions", "a", "browser-session")
	c.Port = freedPort(t)
	c.Executable = launchingExe(t, f)
	if ws, err := Ensure(c); err != nil || ws != f.ws {
		t.Fatalf("ensure: %q %v", ws, err)
	}
	if ws := readSession(c); ws != f.ws || len(f.paramsOf("Target.createTarget")) != 0 {
		t.Errorf("recorded %q", ws)
	}
	for _, dir := range []string{c.ProfileDir, filepath.Dir(c.SessionFile)} {
		if st, err := os.Stat(dir); err != nil || st.Mode().Perm() != 0o700 && runtime.GOOS != "windows" {
			t.Errorf("%s not made private: %v", dir, err)
		}
	}
	// The browser it launched answers: the next call reuses it.
	if ws, err := Ensure(c); err != nil || ws != f.ws || launches(c.Executable) != 1 {
		t.Errorf("again: %q %v, %d launches", ws, err, launches(c.Executable))
	}
}

// A browser that comes up somewhere other than 127.0.0.1 on the session's port (another session's
// browser took the port first, so this one listened on [::1] or another port) is not the session's:
// it is closed, never recorded, and Ensure fails once it has tried three times.
func TestEnsureRefusesBrowserOffItsPort(t *testing.T) {
	t.Parallel()
	elsewhere := newFakeBrowser(t)
	c := quietConfig(t)
	c.Executable = fakeExe(t, `echo x >> "$(dirname "$0")/ran"; echo "DevTools listening on `+elsewhere.ws+`" >&2`)
	if _, err := Ensure(c); err == nil || err.Error() != "The test browser would not start cleanly. Quit it and try again." {
		t.Errorf("browser off its port: %v", err)
	}
	if !elsewhere.closed.Load() {
		t.Error("the browser that came up elsewhere was left running")
	}
	if ws := readSession(c); ws != "" {
		t.Errorf("recorded %q", ws)
	}
	if n := launches(c.Executable); n != 3 {
		t.Errorf("launched %d times, want 3", n)
	}
}

// When the session cannot be recorded, the browser just launched is closed again: next time it would
// look like someone else's.
func TestEnsureUnrecordedSession(t *testing.T) {
	t.Parallel()
	f := unstartedFakeBrowser(t)
	c := tempConfig(t)
	blocker := filepath.Join(t.TempDir(), "file")
	os.WriteFile(blocker, nil, 0o600)
	c.SessionFile = filepath.Join(blocker, "browser-session") // its folder is a file
	c.Port = freedPort(t)
	c.Executable = launchingExe(t, f)
	if _, err := Ensure(c); err == nil || !strings.Contains(err.Error(), "Could not record the browser session") || !f.closed.Load() {
		t.Errorf("unrecorded: %v, closed %v", err, f.closed.Load())
	}
}

// EnsureDir may refuse to make the profile folder (its data was deleted): nothing is launched.
func TestEnsureRefusedProfile(t *testing.T) {
	t.Parallel()
	c := quietConfig(t)
	c.Executable = fakeExe(t, `echo "launched" > "$(dirname "$0")/ran"`)
	c.EnsureDir = func(string, os.FileMode) error { return errors.New("the data was deleted") }
	if _, err := Ensure(c); err == nil || err.Error() != "Could not prepare the browser profile: the data was deleted" {
		t.Errorf("refused profile: %v", err)
	}
	if exists(filepath.Join(filepath.Dir(c.Executable), "ran")) {
		t.Error("the browser started although its profile was refused")
	}
}

// A browser that exits before it opens its port fails Ensure with the launch's message.
func TestEnsureLaunchFails(t *testing.T) {
	t.Parallel()
	c := quietConfig(t)
	c.Executable = fakeExe(t, `echo "no debugging" >&2; exit 3`)
	if _, err := Ensure(c); err == nil || !strings.HasPrefix(err.Error(), "The browser exited before its debugging port opened (exit status 3") {
		t.Errorf("ensure: %v", err)
	}
}

// A profile held by something that cannot be checked is neither launched on nor stopped: the person is
// asked to quit it.
func TestEnsureUncheckableProfile(t *testing.T) {
	t.Parallel()
	c := quietConfig(t)
	c.Executable = fakeExe(t, `echo "launched" > "$(dirname "$0")/ran"`)
	holdLockfile(t, c.ProfileDir)
	if _, err := Ensure(c); err == nil || err.Error() != "The test browser is open but does not answer. Quit it and try again." {
		t.Errorf("ensure: %v", err)
	}
	if exists(filepath.Join(filepath.Dir(c.Executable), "ran")) {
		t.Error("launched on a held profile")
	}
}

// The session's own browser that holds the profile but does not answer is stopped first, and the
// browser launched again.
func TestEnsureReplacesAStaleBrowser(t *testing.T) {
	t.Parallel()
	f := unstartedFakeBrowser(t)
	c := tempConfig(t)
	c.Port = freedPort(t)
	c.Executable = launchingExe(t, f)
	stale := fakeHolder(t, c.ProfileDir)
	if ws, err := Ensure(c); err != nil || ws != f.ws {
		t.Fatalf("ensure: %q %v", ws, err)
	}
	if alive(t, stale.Process.Pid) {
		t.Error("the stale browser still runs")
	}
	if n := launches(c.Executable); n != 1 {
		t.Errorf("launched %d times", n)
	}
}

// When another program holds the port, the browser starts on a free one, kept with SavePort. When
// SavePort cannot keep it, nothing is launched, and the error says why.
func TestEnsureMovesOffATakenPort(t *testing.T) {
	t.Parallel()
	f := unstartedFakeBrowser(t)
	c := tempConfig(t)
	c.Port = silentListener(t)
	c.Executable = launchingExe(t, f)
	saved := 0
	c.SavePort = func(port int) error { saved = port; return nil }
	ws, err := Ensure(c)
	if err != nil || saved == 0 || saved == c.Port || f.port != saved || !onPort(ws, saved) {
		t.Fatalf("ensure: %q %v, saved port %d", ws, err, saved)
	}

	ro := tempConfig(t) // another session: c's own calls now follow its move (TestEnsureOneSessionOnTakenPort)
	ro.Port, ro.Executable = c.Port, c.Executable
	ro.SavePort = func(int) error { return errors.New("settings are read-only") }
	if _, err := Ensure(ro); err == nil || !strings.Contains(err.Error(), "moving to another port failed: settings are read-only") {
		t.Fatalf("unsaved move: %v", err)
	}
	if n := launches(c.Executable); n != 1 {
		t.Errorf("launched %d times, want only the first", n)
	}
}

// A launch that fails after a move says the port moved, so the person knows where the settings stand.
func TestEnsureMovedThenFailed(t *testing.T) {
	t.Parallel()
	c := tempConfig(t)
	c.Port = silentListener(t)
	c.Executable = fakeExe(t, `exit 3`)
	from := c.Port
	if _, err := Ensure(c); err == nil || !strings.HasPrefix(err.Error(), "Port ") || !strings.Contains(err.Error(), "taken by another program, so the test browser now uses port") || !strings.Contains(err.Error(), "exited before its debugging port opened") {
		t.Errorf("moved, then failed: %v (from %d)", err, from)
	}
}

// Two calls on one session at once in this process launch its browser once: the second waits for
// the first and finds the browser it opened.
func TestEnsureOneSessionConcurrently(t *testing.T) {
	t.Parallel()
	f := unstartedFakeBrowser(t)
	c := tempConfig(t)
	c.Port = freedPort(t)
	c.Executable = launchingExe(t, f)
	var wg sync.WaitGroup
	errs := make([]error, 4)
	for i := range errs {
		wg.Go(func() { _, errs[i] = Ensure(c) })
	}
	wg.Wait()
	for _, err := range errs {
		if err != nil {
			t.Errorf("ensure: %v", err)
		}
	}
	if n := launches(c.Executable); n != 1 {
		t.Errorf("launched %d times", n)
	}
}

// Calls that wait while another moves the session off a port another program holds use the new port:
// one browser is launched, not one per call.
// Not parallel: it frees a port and expects it to stay free, and the package's parallel tests take
// ports the system hands out, which can be that one.
func TestEnsureOneSessionOnTakenPort(t *testing.T) {
	f := unstartedFakeBrowser(t)
	c := tempConfig(t)
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	c.Port = l.Addr().(*net.TCPAddr).Port
	c.Executable = launchingExe(t, f)
	var wg sync.WaitGroup
	ws := make([]string, 4)
	errs := make([]error, 4)
	for i := range errs {
		wg.Go(func() { ws[i], errs[i] = Ensure(c) })
	}
	wg.Wait()
	for i, err := range errs {
		if err != nil || ws[i] != ws[0] {
			t.Errorf("ensure %d: %q, %v (first: %q)", i, ws[i], err, ws[0])
		}
	}
	if n := launches(c.Executable); n != 1 {
		t.Errorf("launched %d times", n)
	}

	// Once the other program lets go, a Config naming the old port (the person set it back) is used
	// as it is: the move is followed only while the old port is taken.
	l.Close()
	if back, err := Ensure(c); err != nil || back == ws[0] || !onPort(back, c.Port) {
		t.Errorf("back on the freed port: %q, %v", back, err)
	}
	if n := launches(c.Executable); n != 2 {
		t.Errorf("launched %d times in all, want a second launch on the freed port", n)
	}
}
