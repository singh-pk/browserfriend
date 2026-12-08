package browser

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// On macOS a browser in an app bundle starts through LaunchServices in the background; anything else,
// and every other system, starts directly.
func TestAppBundle(t *testing.T) {
	t.Parallel()

	chrome := "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome"
	for _, test := range []struct{ goos, executable, want string }{
		{"darwin", chrome, "/Applications/Google Chrome.app"},
		{"darwin", "/Users/me/Apps/Brave Browser.app/Contents/MacOS/Brave Browser", "/Users/me/Apps/Brave Browser.app"},
		{"darwin", "/tmp/chrome-wrapper.sh", ""},
		{"linux", "/usr/bin/google-chrome", ""},
		{"windows", `C:\Program Files\Google\Chrome\Application\chrome.exe`, ""},
		{"linux", chrome, ""},
	} {
		if got := appBundle(test.goos, test.executable); got != test.want {
			t.Errorf("%s %s: %q, want %q", test.goos, test.executable, got, test.want)
		}
	}
}

// A browser started directly hands over its address from stderr; one that exits first, or cannot
// start, gives the person a message instead.
func TestLaunch(t *testing.T) {
	t.Parallel()

	const webSocket = "ws://127.0.0.1:9333/devtools/browser/abc"
	if got, failure := launch(fakeExecutable(t, `echo "DevTools listening on `+webSocket+`" >&2`), nil, 10*time.Second); got != webSocket || failure != "" {
		t.Errorf("started: %q %q", got, failure)
	}

	if got, failure := launch(fakeExecutable(t, `echo "no debugging" >&2; exit 3`), nil, 10*time.Second); got != "" || !strings.HasPrefix(failure, "The browser exited before its debugging port opened (exit status 3") {
		t.Errorf("exited: %q %q", got, failure)
	}

	if _, failure := launch(filepath.Join(t.TempDir(), "missing"), nil, 10*time.Second); !strings.HasPrefix(failure, "Could not start the browser: ") {
		t.Errorf("missing exe: %q", failure)
	}
}

// awaitDevTools takes the address whenever it comes, even after the browser exited (the line can
// still be in the pipe), and otherwise says whether the browser exited or never answered.
func TestAwaitDevTools(t *testing.T) {
	t.Parallel()

	const (
		webSocket = "ws://127.0.0.1:9333/devtools/browser/abc"
		silent    = "Browser started but its debugging port did not answer within 0 seconds."
	)

	exitErr := errors.New("exit status 1")

	for _, test := range []struct {
		name      string
		ready     []string // sent on ready before it closes; nil: ready stays open
		exited    bool     // the browser exited
		webSocket string
		failure   string
	}{
		{"address", []string{webSocket}, false, webSocket, ""},
		{"address, then exit", []string{webSocket}, true, webSocket, ""},
		{"no address, exited", []string{}, true, "", "The browser exited before its debugging port opened (exit status 1)."},
		{"no address, still running", []string{}, false, "", silent},
		{"silent", nil, false, "", silent},
		{"exited, stream still open", nil, true, "", silent},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			ready := make(chan string, 1)
			for _, address := range test.ready {
				ready <- address
			}

			if test.ready != nil {
				close(ready)
			}

			exited := make(chan error, 1)
			if test.exited {
				exited <- exitErr
			}

			webSocket, failure := awaitDevTools(ready, exited, 50*time.Millisecond)
			if webSocket != test.webSocket || failure != test.failure {
				t.Errorf("got %q %q, want %q %q", webSocket, failure, test.webSocket, test.failure)
			}
		})
	}
}

// The debugging address comes from a whole "DevTools listening on" line of the browser's stderr file.
func TestDevToolsURLIn(t *testing.T) {
	t.Parallel()

	for input, want := range map[string]string{
		"\nDevTools listening on ws://127.0.0.1:9333/devtools/browser/0b6c\n":                 "ws://127.0.0.1:9333/devtools/browser/0b6c",
		"[1:2:WARNING] x\nDevTools listening on ws://127.0.0.1:9333/devtools/browser/a\nmore": "ws://127.0.0.1:9333/devtools/browser/a",
		"DevTools listening on ws://127.0.0.1:9333/devtools/brow":                             "",
		"DevTools listening on \n": "",
		"":                         "",
		"nothing here\n":           "",
		"DevTools listening on http://127.0.0.1:9333/x\n": "",
	} {
		if got := devToolsURLIn([]byte(input)); got != want {
			t.Errorf("devToolsURLIn(%q) = %q, want %q", input, got, want)
		}
	}
}

func TestArgValue(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		args []string
		want string
	}{
		{[]string{"--a=1", "--user-data-dir=/p q", "--user-data-dir=/r"}, "/p q"},
		{[]string{"--a=1"}, ""},
		{nil, ""},
	} {
		if got := argValue(test.args, "--user-data-dir="); got != test.want {
			t.Errorf("argValue(%q) = %q, want %q", test.args, got, test.want)
		}
	}
}
