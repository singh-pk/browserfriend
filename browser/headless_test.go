package browser

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// temporaryFolder points os.TempDir at a folder of the test's own, so what Headless leaves there can be
// seen. Tests that call it cannot run in parallel.
func temporaryFolder(t *testing.T) string {
	t.Helper()

	folder := t.TempDir()
	t.Setenv("TMPDIR", folder)

	return folder
}

// The browser starts headless as LaunchArgs says, on a temporary profile of its own, and hands over
// its address; stop asks it to close, removes the profile, and is safe to call twice.
func TestHeadlessStartsAndStops(t *testing.T) {
	fake := newFakeBrowser(t)
	folder := temporaryFolder(t)
	executable := fakeExecutable(t, `echo "$@" > "$(dirname "$0")/args"; echo "DevTools listening on `+fake.webSocket+`" >&2`)

	webSocket, stop, err := Headless(executable)
	if err != nil || webSocket != fake.webSocket {
		t.Fatalf("headless: %q %v", webSocket, err)
	}

	entries, _ := os.ReadDir(folder)
	if len(entries) != 1 || !strings.HasPrefix(entries[0].Name(), "browserfriend-headless-") {
		t.Fatalf("profile: %v", entries)
	}

	args, _ := os.ReadFile(filepath.Join(filepath.Dir(executable), "args"))
	for _, want := range []string{"--headless=new", "--remote-debugging-port=0", "--remote-debugging-address=127.0.0.1", "--disable-renderer-backgrounding", "--user-data-dir=" + filepath.Join(folder, entries[0].Name())} {
		if !strings.Contains(string(args), want) {
			t.Errorf("started without %s: %s", want, args)
		}
	}

	stop()
	stop()

	if !fake.called("Browser.close") {
		t.Error("not asked to close")
	}

	if entries, _ := os.ReadDir(folder); len(entries) != 0 {
		t.Errorf("left behind: %v", entries)
	}
}

// A browser that is missing, or exits before it opens its port, fails the start and leaves no profile
// behind.
func TestHeadlessFails(t *testing.T) {
	folder := temporaryFolder(t)

	if _, _, err := Headless(filepath.Join(t.TempDir(), "missing-chrome")); err == nil || !strings.Contains(err.Error(), "Could not start the browser") {
		t.Errorf("a missing browser: %v", err)
	}

	if _, _, err := Headless(fakeExecutable(t, `echo "no debugging" >&2; exit 3`)); err == nil || !strings.Contains(err.Error(), "exited before its debugging port opened") {
		t.Errorf("a browser that exits: %v", err)
	}

	if entries, _ := os.ReadDir(folder); len(entries) != 0 {
		t.Errorf("left behind: %v", entries)
	}
}

// closeBrowser reports whether the browser was reached.
func TestCloseBrowser(t *testing.T) {
	t.Parallel()

	fake := newFakeBrowser(t)
	if !closeBrowser(fake.webSocket) || !fake.called("Browser.close") {
		t.Error("the browser was not asked")
	}

	if closeBrowser("ws://127.0.0.1:" + strconv.Itoa(closedPort(t)) + "/devtools/browser/x") {
		t.Error("an unreachable browser counted as asked")
	}
}
