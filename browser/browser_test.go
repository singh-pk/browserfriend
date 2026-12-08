package browser

import (
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"slices"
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
	for _, arg := range args {
		for _, flag := range banned {
			if strings.HasPrefix(arg, flag) {
				t.Errorf("launch flag %q looks like automation", arg)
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

	// Chrome's own log only with Config.Console.
	if slices.Contains(args, "--enable-logging") || !slices.Contains(LaunchArgs(Config{Console: true}), "--enable-logging") {
		t.Error("--enable-logging not tied to Config.Console")
	}
}

// Find takes the configured executable when it exists, else the first installed one of the kind asked
// for; chrome, edge and brave have install locations on every system.
func TestFind(t *testing.T) {
	t.Parallel()

	folder := t.TempDir()
	executable := filepath.Join(folder, "chrome")
	os.WriteFile(executable, []byte("#!/bin/sh\n"), 0o755)

	if got := Find(Config{Executable: executable, Browser: "chrome"}); got != executable {
		t.Errorf("an existing configured executable wins: %q", got)
	}

	if got := Find(Config{Executable: filepath.Join(folder, "missing"), Browser: "no-such-browser"}); got != "" {
		t.Errorf("unknown browser with a missing executable: %q", got)
	}

	for _, name := range []string{"chrome", "edge", "brave"} {
		if _, ok := candidates()[name]; !ok {
			t.Errorf("no install locations for %s", name)
		}
	}

	// With nothing configured, the installed browser found is one of chrome's install locations.
	if got := Find(Config{}); got != "" && !strings.Contains(strings.Join(candidates()["chrome"], "\n"), got) {
		t.Errorf("found %q, not an install location of chrome", got)
	}
}

func TestWebSocketURL(t *testing.T) {
	t.Parallel()

	fake := newFakeBrowser(t)

	config := fake.config(Config{})
	if got := WebSocketURL(config); got != fake.webSocket {
		t.Errorf("running browser: %q", got)
	}

	fake.set(func() { fake.status = 500 })

	if got := WebSocketURL(config); got != "" {
		t.Errorf("a 500 is not a browser: %q", got)
	}

	if got := WebSocketURL(Config{Port: closedPort(t)}); got != "" {
		t.Errorf("nothing on the port: %q", got)
	}
}

func TestReadDevToolsURL(t *testing.T) {
	t.Parallel()

	stderr := io.NopCloser(strings.NewReader("[1:2] some warning\nDevTools listening on ws://127.0.0.1:4242/devtools/browser/abc \nmore\n"))
	if webSocket := <-readDevToolsURL(stderr); webSocket != "ws://127.0.0.1:4242/devtools/browser/abc" {
		t.Errorf("ws %q", webSocket)
	}

	if webSocket, ok := <-readDevToolsURL(io.NopCloser(strings.NewReader("crashed\n"))); ok {
		t.Errorf("a stream without the line gave %q", webSocket)
	}
}

// A browser counts as on the session's port only at 127.0.0.1 on exactly that port.
func TestOnPort(t *testing.T) {
	t.Parallel()

	for webSocket, want := range map[string]bool{
		"ws://127.0.0.1:9333/devtools/browser/x":  true,
		"ws://[::1]:9333/devtools/browser/x":      false,
		"ws://localhost:9333/devtools/browser/x":  false,
		"ws://127.0.0.1:93330/devtools/browser/x": false,
		"::": false,
	} {
		if onPort(webSocket, 9333) != want {
			t.Errorf("onPort(%s, 9333) != %v", webSocket, want)
		}
	}
}

func TestEnsureWithoutLaunching(t *testing.T) {
	t.Parallel()
	fake := newFakeBrowser(t)
	config := fake.config(temporaryConfig(t))
	saved := 0
	config.SavePort = func(port int) error { saved = port; return nil }

	// Someone else's browser on the port is left alone: Ensure would move to another port, and with no
	// browser installed it stops before changing anything.
	if _, err := Ensure(config); !errors.Is(err, ErrNotFound) || err.Error() != "could not find no-such-browser: set the browser's executable in settings" || fake.called("Target.createTarget") {
		t.Errorf("Ensure beside someone else's browser: %v", err)
	}

	if saved != 0 {
		t.Errorf("port moved although nothing could be launched: %v", saved)
	}

	recordSession(config, record{webSocket: fake.webSocket})

	if webSocket, err := Ensure(config); err != nil || webSocket != fake.webSocket {
		t.Errorf("Ensure: %q %v", webSocket, err)
	}

	gone := config

	gone.Port = closedPort(t)
	if _, err := Ensure(gone); err == nil || !strings.Contains(err.Error(), "could not find") {
		t.Errorf("Ensure with no browser: %v", err)
	}

	if exists(config.ProfileDir) {
		t.Error("profile directory made although nothing was started")
	}
}

// Ensure launches the browser, takes its address from stderr (even when the process is gone by the
// time it is read) and records it, so ownedWebSocket recognises this launch. It opens no tab. The
// profile and the session file's folder are made private (0700).
func TestEnsureLaunches(t *testing.T) {
	t.Parallel()

	fake := unstartedFakeBrowser(t)
	config := temporaryConfig(t)
	config.SessionFile = filepath.Join(filepath.Dir(config.SessionFile), "sessions", "a", "browser-session")
	config.Port = freedPort(t)

	config.Executable = launchingExecutable(t, fake)
	if webSocket, err := Ensure(config); err != nil || webSocket != fake.webSocket {
		t.Fatalf("ensure: %q %v", webSocket, err)
	}

	if session := readSession(config); session != (record{webSocket: fake.webSocket}) || len(fake.paramsOf("Target.createTarget")) != 0 {
		t.Errorf("recorded %+v", session)
	}

	for _, folder := range []string{config.ProfileDir, filepath.Dir(config.SessionFile)} {
		if info, err := os.Stat(folder); err != nil || info.Mode().Perm() != 0o700 && runtime.GOOS != "windows" {
			t.Errorf("%s not made private: %v", folder, err)
		}
	}

	// The browser it launched answers: the next call reuses it.
	if webSocket, err := Ensure(config); err != nil || webSocket != fake.webSocket || launches(config.Executable) != 1 {
		t.Errorf("again: %q %v, %d launches", webSocket, err, launches(config.Executable))
	}
}

// A browser that comes up somewhere other than 127.0.0.1 on the session's port (another session's
// browser took the port first, so this one listened on [::1] or another port) is not the session's:
// it is closed, never recorded, and Ensure fails once it has tried three times.
func TestEnsureRefusesBrowserOffItsPort(t *testing.T) {
	t.Parallel()

	elsewhere := newFakeBrowser(t)
	config := quietConfig(t)

	config.Executable = fakeExecutable(t, `echo x >> "$(dirname "$0")/ran"; echo "DevTools listening on `+elsewhere.webSocket+`" >&2`)
	if _, err := Ensure(config); err == nil || err.Error() != "The browserfriend browser would not start cleanly. Quit it and try again" {
		t.Errorf("browser off its port: %v", err)
	}

	if !elsewhere.closed.Load() {
		t.Error("the browser that came up elsewhere was left running")
	}

	if webSocket := readSession(config).webSocket; webSocket != "" {
		t.Errorf("recorded %q", webSocket)
	}

	if count := launches(config.Executable); count != 3 {
		t.Errorf("launched %d times, want 3", count)
	}
}

// When the session cannot be recorded, the browser just launched is closed again: next time it would
// look like someone else's.
func TestEnsureUnrecordedSession(t *testing.T) {
	t.Parallel()

	fake := unstartedFakeBrowser(t)
	config := temporaryConfig(t)
	blocker := filepath.Join(t.TempDir(), "file")
	os.WriteFile(blocker, nil, 0o600)
	config.SessionFile = filepath.Join(blocker, "browser-session") // its folder is a file
	config.Port = freedPort(t)
	config.Executable = launchingExecutable(t, fake)

	if _, err := Ensure(config); err == nil || !strings.Contains(err.Error(), "Could not record the browser session") || !fake.closed.Load() {
		t.Errorf("unrecorded: %v, closed %v", err, fake.closed.Load())
	}
}

// A profile folder that cannot be made stops the launch.
func TestEnsureRefusedProfile(t *testing.T) {
	t.Parallel()

	config := quietConfig(t)
	config.Executable = fakeExecutable(t, `echo "launched" > "$(dirname "$0")/ran"`)
	blocker := filepath.Join(t.TempDir(), "file")
	os.WriteFile(blocker, nil, 0o600)

	config.ProfileDir = filepath.Join(blocker, "chrome-profile") // its folder is a file
	if _, err := Ensure(config); err == nil || !strings.HasPrefix(err.Error(), "Could not prepare the browser profile: ") {
		t.Errorf("refused profile: %v", err)
	}

	if exists(filepath.Join(filepath.Dir(config.Executable), "ran")) {
		t.Error("the browser started although its profile was refused")
	}
}

// A browser that exits before it opens its port fails Ensure with the launch's message.
func TestEnsureLaunchFails(t *testing.T) {
	t.Parallel()

	config := quietConfig(t)

	config.Executable = fakeExecutable(t, `echo "no debugging" >&2; exit 3`)
	if _, err := Ensure(config); err == nil || !strings.HasPrefix(err.Error(), "The browser exited before its debugging port opened (exit status 3") {
		t.Errorf("ensure: %v", err)
	}
}

// A profile held by something that cannot be checked is neither launched on nor stopped: the person is
// asked to quit it.
func TestEnsureUncheckableProfile(t *testing.T) {
	t.Parallel()

	config := quietConfig(t)
	config.Executable = fakeExecutable(t, `echo "launched" > "$(dirname "$0")/ran"`)
	holdLockfile(t, config.ProfileDir)

	if _, err := Ensure(config); err == nil || err.Error() != "The browserfriend browser is open but does not answer. Quit it and try again" {
		t.Errorf("ensure: %v", err)
	}

	if exists(filepath.Join(filepath.Dir(config.Executable), "ran")) {
		t.Error("launched on a held profile")
	}
}

// The session's own browser that holds the profile but does not answer is stopped first, and the
// browser launched again.
func TestEnsureReplacesAStaleBrowser(t *testing.T) {
	t.Parallel()

	fake := unstartedFakeBrowser(t)
	config := temporaryConfig(t)
	config.Port = freedPort(t)
	config.Executable = launchingExecutable(t, fake)

	stale := fakeHolder(t, config.ProfileDir)
	if webSocket, err := Ensure(config); err != nil || webSocket != fake.webSocket {
		t.Fatalf("ensure: %q %v", webSocket, err)
	}

	if alive(t, stale.Process.Pid) {
		t.Error("the stale browser still runs")
	}

	if count := launches(config.Executable); count != 1 {
		t.Errorf("launched %d times", count)
	}
}

// When another program holds the port, the browser starts on a free one, kept with SavePort. When
// SavePort cannot keep it, nothing is launched, and the error says why.
func TestEnsureMovesOffATakenPort(t *testing.T) {
	t.Parallel()

	fake := unstartedFakeBrowser(t)
	config := temporaryConfig(t)
	config.Port = silentListener(t)
	config.Executable = launchingExecutable(t, fake)
	saved := 0
	config.SavePort = func(port int) error { saved = port; return nil }

	webSocket, err := Ensure(config)
	if err != nil || saved == 0 || saved == config.Port || fake.port != saved || !onPort(webSocket, saved) {
		t.Fatalf("ensure: %q %v, saved port %d", webSocket, err, saved)
	}

	readOnly := temporaryConfig(t) // another session: config's own calls now follow its move (TestEnsureOneSessionOnTakenPort)
	readOnly.Port, readOnly.Executable = config.Port, config.Executable

	readOnly.SavePort = func(int) error { return errors.New("settings are read-only") }
	if _, err := Ensure(readOnly); err == nil || !strings.Contains(err.Error(), "moving to another port failed: settings are read-only") {
		t.Fatalf("unsaved move: %v", err)
	}

	if count := launches(config.Executable); count != 1 {
		t.Errorf("launched %d times, want only the first", count)
	}
}

// A launch that fails after a move says the port moved, so the person knows where the settings stand.
func TestEnsureMovedThenFailed(t *testing.T) {
	t.Parallel()

	config := temporaryConfig(t)
	config.Port = silentListener(t)
	config.Executable = fakeExecutable(t, `exit 3`)

	from := config.Port
	if _, err := Ensure(config); err == nil || !strings.HasPrefix(err.Error(), "Port ") || !strings.Contains(err.Error(), "taken by another program, so the browserfriend browser now uses port") || !strings.Contains(err.Error(), "exited before its debugging port opened") {
		t.Errorf("moved, then failed: %v (from %d)", err, from)
	}
}

// Two calls on one session at once in this process launch its browser once: the second waits for
// the first and finds the browser it opened.
func TestEnsureOneSessionConcurrently(t *testing.T) {
	t.Parallel()

	fake := unstartedFakeBrowser(t)
	config := temporaryConfig(t)
	config.Port = freedPort(t)
	config.Executable = launchingExecutable(t, fake)

	var group sync.WaitGroup

	failures := make([]error, 4)
	for i := range failures {
		group.Go(func() { _, failures[i] = Ensure(config) })
	}

	group.Wait()

	for _, err := range failures {
		if err != nil {
			t.Errorf("ensure: %v", err)
		}
	}

	if count := launches(config.Executable); count != 1 {
		t.Errorf("launched %d times", count)
	}
}

// Calls that wait while another moves the session off a port another program holds use the new port:
// one browser is launched, not one per call.
// Not parallel: it frees a port and expects it to stay free, and the package's parallel tests take
// ports the system hands out, which can be that one.
func TestEnsureOneSessionOnTakenPort(t *testing.T) {
	fake := unstartedFakeBrowser(t)
	config := temporaryConfig(t)

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()

	config.Port = listener.Addr().(*net.TCPAddr).Port
	config.Executable = launchingExecutable(t, fake)

	var group sync.WaitGroup

	webSockets := make([]string, 4)

	failures := make([]error, 4)
	for i := range failures {
		group.Go(func() { webSockets[i], failures[i] = Ensure(config) })
	}

	group.Wait()

	for i, err := range failures {
		if err != nil || webSockets[i] != webSockets[0] {
			t.Errorf("ensure %d: %q, %v (first: %q)", i, webSockets[i], err, webSockets[0])
		}
	}

	if count := launches(config.Executable); count != 1 {
		t.Errorf("launched %d times", count)
	}

	// Once the other program lets go, a Config naming the old port (the person set it back) is used
	// as it is: the move is followed only while the old port is taken.
	listener.Close()

	if back, err := Ensure(config); err != nil || back == webSockets[0] || !onPort(back, config.Port) {
		t.Errorf("back on the freed port: %q, %v", back, err)
	}

	if count := launches(config.Executable); count != 2 {
		t.Errorf("launched %d times in all, want a second launch on the freed port", count)
	}
}
