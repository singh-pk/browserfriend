package browser

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A browser started directly hands over its address from stderr; one that exits first, or cannot
// start, gives the person a message instead.
func TestLaunch(t *testing.T) {
	t.Parallel()

	const webSocket = "ws://127.0.0.1:9333/devtools/browser/abc"
	if got, failure := launch(fakeExecutable(t, `echo "DevTools listening on `+webSocket+`" >&2`), "", nil, 10*time.Second); got != webSocket || failure != "" {
		t.Errorf("started: %q %q", got, failure)
	}

	if got, failure := launch(fakeExecutable(t, `echo "no debugging" >&2; exit 3`), "", nil, 10*time.Second); got != "" || !strings.HasPrefix(failure, "The browser exited before its debugging port opened (exit status 3") {
		t.Errorf("exited: %q %q", got, failure)
	}

	if _, failure := launch(filepath.Join(t.TempDir(), "missing"), "", nil, 10*time.Second); !strings.HasPrefix(failure, "Could not start the browser: ") {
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
