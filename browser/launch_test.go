package browser

import (
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/singh-pk/browserfriend/cdp"
)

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

// fakeExe writes a shell script standing in for Chrome.
func fakeExe(t *testing.T, script string) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("shell script stands in for the browser")
	}
	exe := filepath.Join(t.TempDir(), "chrome")
	if err := os.WriteFile(exe, []byte("#!/bin/sh\n"+script+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return exe
}

// launchingExe is a fake Chrome that brings f up on the port it is told (--remote-debugging-port) and
// prints its address, as Chrome does. The test's own process serves f: the script asks for it by
// writing the port to a file and waits until it answers.
func launchingExe(t *testing.T, f *fakeBrowser) string {
	t.Helper()
	exe := fakeExe(t, `echo x >> "$(dirname "$0")/ran"
for a; do case "$a" in --remote-debugging-port=*) port="${a#*=}";; esac; done
d="$(dirname "$0")"
echo "$port" > "$d/want.tmp" && mv "$d/want.tmp" "$d/want"
for i in $(seq 100); do [ -f "$d/up" ] && break; sleep 0.05; done
echo "DevTools listening on ws://127.0.0.1:$port/devtools/browser/0b6c1f2e-1234" >&2`)
	dir := filepath.Dir(exe)
	done := make(chan struct{})
	t.Cleanup(func() { close(done) })
	go func() {
		for {
			select {
			case <-done:
				return
			case <-time.After(20 * time.Millisecond):
			}
			b, err := os.ReadFile(filepath.Join(dir, "want"))
			if err != nil {
				continue
			}
			ln, err := net.Listen("tcp", "127.0.0.1:"+strings.TrimSpace(string(b)))
			if err != nil {
				t.Error(err)
				return
			}
			f.serve(t, ln)
			os.WriteFile(filepath.Join(dir, "up"), nil, 0o600)
			return
		}
	}()
	return exe
}

// freedPort is a local port that was free a moment ago.
func freedPort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	return ln.Addr().(*net.TCPAddr).Port
}

// Start launches the browser, takes its address from stderr (even when the process is gone by the
// time it is read) and records it, so Owned recognises this launch. The person asked for it, so it
// opens a new tab page without focus and is not marked as started for the engine's own work.
func TestStartLaunches(t *testing.T) {
	t.Parallel()
	f := unstartedFakeBrowser(t)
	c := tempConfig(t)
	c.Port = freedPort(t)
	c.Executable = launchingExe(t, f)
	r := Start(c, nil, &cdp.Tabs{})
	if !r.OK || r.AlreadyRunning || r.Message != "Opened the test browser." {
		t.Fatalf("start: %+v", r)
	}
	if ws, auto := readSession(c); ws != f.ws || auto {
		t.Errorf("recorded session %q auto %v", ws, auto)
	}
	if c := f.paramsOf("Target.createTarget"); len(c) != 1 || c[0]["url"] != newTabPage || c[0]["focus"] != false {
		t.Errorf("tabs opened: %v", c)
	}
	if st, err := os.Stat(c.ProfileDir); err != nil || st.Mode().Perm() != 0o700 && runtime.GOOS != "windows" {
		t.Errorf("profile dir not made private: %v", err)
	}

}

// Started for the engine's own work: no tab, and marked so Finish may close it again. The session
// file's folder is made private (0700), as the profile's is.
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
	if ws, auto := readSession(c); ws != f.ws || !auto || len(f.paramsOf("Target.createTarget")) != 0 {
		t.Errorf("engine's own launch: recorded %q auto %v", ws, auto)
	}
	if st, err := os.Stat(filepath.Dir(c.SessionFile)); err != nil || st.Mode().Perm() != 0o700 {
		t.Errorf("session folder not made private: %v", err)
	}
	// The product refuses to make the session's folder (its data was deleted): nothing is written there.
	c.SessionFile = filepath.Join(filepath.Dir(c.SessionFile), "deleted", "browser-session")
	sessions := c.SessionFile
	c.EnsureDir = func(dir string, perm os.FileMode) error {
		if perm != 0o700 {
			t.Errorf("folder asked for with %v", perm)
		}
		if dir == filepath.Dir(sessions) {
			return errors.New("the data was deleted")
		}
		return os.MkdirAll(dir, perm)
	}
	if err := recordSession(c, f.ws, true); err == nil || exists(filepath.Dir(sessions)) {
		t.Errorf("session written into a refused folder: %v", err)
	}
}

// A browser that comes up somewhere other than 127.0.0.1 on the session's port (another session's
// browser took the port first, so this one listened on [::1] or another port) is not the session's:
// it is closed, never recorded, and the start fails.
func TestStartRefusesBrowserOffItsPort(t *testing.T) {
	t.Parallel()
	elsewhere := newFakeBrowser(t)
	c := tempConfig(t)
	c.Port = closedPort(t)
	c.Executable = fakeExe(t, `echo "DevTools listening on `+elsewhere.ws+`" >&2`)
	r := Start(c, nil, &cdp.Tabs{})
	if r.OK || r.Code != "unclean" {
		t.Errorf("browser off its port: %+v", r)
	}
	if !elsewhere.closed.Load() {
		t.Error("the browser that came up elsewhere was left running")
	}
	if ws, _ := readSession(c); ws != "" {
		t.Errorf("recorded %q", ws)
	}
	for _, ws := range []string{"ws://[::1]:9333/devtools/browser/x", "ws://localhost:9333/devtools/browser/x", "ws://127.0.0.1:93330/devtools/browser/x", "::"} {
		if onPort(ws, 9333) {
			t.Errorf("%s taken for 127.0.0.1:9333", ws)
		}
	}
	if !onPort("ws://127.0.0.1:9333/devtools/browser/x", 9333) {
		t.Error("the right address refused")
	}
}

// When the session cannot be recorded, the browser just launched is closed again: next time it would
// look like someone else's.
func TestStartUnrecordedSession(t *testing.T) {
	t.Parallel()
	f := unstartedFakeBrowser(t)
	c := tempConfig(t)
	blocker := filepath.Join(t.TempDir(), "file")
	os.WriteFile(blocker, nil, 0o600)
	c.SessionFile = filepath.Join(blocker, "browser-session") // its folder is a file
	c.Port = freedPort(t)
	c.Executable = launchingExe(t, f)
	if r := Start(c, nil, &cdp.Tabs{}); r.OK || r.Code != "session" || !f.closed.Load() {
		t.Errorf("unrecorded: %+v, closed %v", r, f.closed.Load())
	}
}

// When another program holds the port, the browser starts on a free one, kept with SavePort. When
// the product cannot keep it, nothing is launched.
func TestStartMovesOffATakenPort(t *testing.T) {
	t.Parallel()
	f := unstartedFakeBrowser(t)
	c := tempConfig(t)
	c.Port = silentListener(t)
	c.Executable = launchingExe(t, f)
	saved := 0
	c.SavePort = func(port int) error { saved = port; return nil }
	r := Start(c, nil, &cdp.Tabs{})
	if !r.OK || saved == 0 || saved == c.Port || f.port != saved || r.BrowserURL != URL(Config{Port: saved}) || !strings.Contains(r.Message, "(saved in settings)") {
		t.Fatalf("start: %+v, saved port %d", r, saved)
	}
	ro := tempConfig(t) // another session: c's own calls now follow its move (TestEnsureOneSessionOnTakenPort)
	ro.Port, ro.Executable = c.Port, c.Executable
	ro.SavePort = func(int) error { return errors.New("settings are read-only") }
	if r := Start(ro, nil, &cdp.Tabs{}); r.OK || r.Code != "port" || !strings.Contains(r.Message, "settings are read-only") {
		t.Fatalf("unsaved move: %+v", r)
	}
}

// On macOS a browser in an app bundle starts through LaunchServices in the background; anything else,
// and every other system, starts directly.
func TestAppBundle(t *testing.T) {
	t.Parallel()
	chrome := "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome"
	for _, c := range []struct{ goos, exe, want string }{
		{"darwin", chrome, "/Applications/Google Chrome.app"},
		{"darwin", "/Users/me/Apps/Brave Browser.app/Contents/MacOS/Brave Browser", "/Users/me/Apps/Brave Browser.app"},
		{"darwin", "/tmp/chrome-wrapper.sh", ""},
		{"linux", "/usr/bin/google-chrome", ""},
		{"windows", `C:\Program Files\Google\Chrome\Application\chrome.exe`, ""},
		{"linux", chrome, ""},
	} {
		if got := appBundle(c.goos, c.exe); got != c.want {
			t.Errorf("%s %s: %q, want %q", c.goos, c.exe, got, c.want)
		}
	}
}

func TestLaunchFailures(t *testing.T) {
	t.Parallel()
	exe := fakeExe(t, `echo "no debugging" >&2; exit 3`)
	if ws, msg := launch(exe, nil, 10*time.Second); ws != "" || !strings.HasPrefix(msg, "The browser exited before its debugging port opened (exit status 3") {
		t.Errorf("exited: %q %q", ws, msg)
	}
	if _, msg := launch(filepath.Join(t.TempDir(), "missing"), nil, 10*time.Second); !strings.HasPrefix(msg, "Could not start the browser: ") {
		t.Errorf("missing exe: %q", msg)
	}
	// Start says why in a code too, for usage stats.
	c := tempConfig(t)
	c.Port = closedPort(t)
	c.Executable = exe
	if r := Start(c, nil, &cdp.Tabs{}); r.OK || r.Code != "launch" {
		t.Errorf("start: %+v", r)
	}
}

// The debugging address comes from a whole "DevTools listening on" line of the browser's stderr file.
func TestDevToolsURLIn(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]string{
		"\nDevTools listening on ws://127.0.0.1:9333/devtools/browser/0b6c\n":                 "ws://127.0.0.1:9333/devtools/browser/0b6c",
		"[1:2:WARNING] x\nDevTools listening on ws://127.0.0.1:9333/devtools/browser/a\nmore": "ws://127.0.0.1:9333/devtools/browser/a",
		"DevTools listening on ws://127.0.0.1:9333/devtools/brow":                             "",
		"DevTools listening on \n": "",
		"":                         "",
		"nothing here\n":           "",
		"DevTools listening on http://127.0.0.1:9333/x\n": "",
	} {
		if got := devToolsURLIn([]byte(in)); got != want {
			t.Errorf("devToolsURLIn(%q) = %q, want %q", in, got, want)
		}
	}
	if got := argValue([]string{"--a=1", "--user-data-dir=/p q", "--user-data-dir=/r"}, "--user-data-dir="); got != "/p q" {
		t.Errorf("argValue: %q", got)
	}
	if got := argValue([]string{"--a=1"}, "--user-data-dir="); got != "" {
		t.Errorf("argValue missing: %q", got)
	}
}
