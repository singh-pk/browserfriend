package browser

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// A throwaway headless browser's profile carries the caller's prefix, so the caller's own cleanup
// finds what a crash left; without one, or with a path for a prefix, or with no temporary folder,
// nothing starts.
func TestHeadlessNeedsPrefix(t *testing.T) {
	t.Parallel()

	temporaryFolder := t.TempDir()

	executable := filepath.Join(t.TempDir(), "missing-chrome")
	for _, prefix := range []string{"", "../x-", "a/b-", `a\b-`} {
		if _, _, err := Headless(context.Background(), executable, temporaryFolder, prefix); err == nil || !strings.Contains(err.Error(), "prefix") {
			t.Errorf("prefix %q: %v", prefix, err)
		}
	}

	if _, _, err := Headless(context.Background(), executable, "", "product-print-"); err == nil || !strings.Contains(err.Error(), "temporary folder") {
		t.Errorf("no temporary folder: %v", err)
	}

	if _, _, err := Headless(context.Background(), executable, filepath.Join(temporaryFolder, "missing"), "product-print-"); err == nil {
		t.Error("started in a temporary folder that does not exist")
	}

	if _, _, err := Headless(context.Background(), executable, temporaryFolder, "product-print-"); err == nil {
		t.Error("a missing browser started")
	}

	if entries, _ := os.ReadDir(temporaryFolder); len(entries) != 0 {
		t.Errorf("left behind: %v", entries)
	}
}

// The browser starts headless on a profile of its own in the temporary folder and hands over its
// address; stop asks it to close, removes the profile, and is safe to call twice.
func TestHeadlessStartsAndStops(t *testing.T) {
	t.Parallel()

	fake := newFakeBrowser(t)
	temporaryFolder := t.TempDir()
	executable := fakeExecutable(t, `echo "$@" > "$(dirname "$0")/args"; echo "DevTools listening on `+fake.webSocket+`" >&2`)

	webSocket, stop, err := Headless(context.Background(), executable, temporaryFolder, "product-print-")
	if err != nil || webSocket != fake.webSocket {
		t.Fatalf("headless: %q %v", webSocket, err)
	}

	entries, _ := os.ReadDir(temporaryFolder)
	if len(entries) != 1 || !strings.HasPrefix(entries[0].Name(), "product-print-") {
		t.Fatalf("profile: %v", entries)
	}

	args, _ := os.ReadFile(filepath.Join(filepath.Dir(executable), "args"))
	for _, want := range []string{"--headless=new", "--remote-debugging-port=0", "--remote-debugging-address=127.0.0.1", "--user-data-dir=" + filepath.Join(temporaryFolder, entries[0].Name())} {
		if !strings.Contains(string(args), want) {
			t.Errorf("started without %s: %s", want, args)
		}
	}

	stop()
	stop()

	if !fake.called("Browser.close") {
		t.Error("not asked to close")
	}

	if entries, _ := os.ReadDir(temporaryFolder); len(entries) != 0 {
		t.Errorf("left behind: %v", entries)
	}
}

// A browser that exits, or never opens its port before ctx ends, fails the start and leaves no
// profile behind.
func TestHeadlessFails(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name, script, want string
		wait               time.Duration
	}{
		{"exits", `echo "no debugging" >&2; exit 3`, "exited before its debugging port opened", time.Minute},
		{"never answers", `exec sleep 60`, "did not open its debugging port", 100 * time.Millisecond},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			temporaryFolder := t.TempDir()
			executable := fakeExecutable(t, test.script)

			ctx, cancel := context.WithTimeout(context.Background(), test.wait)
			defer cancel()

			if _, _, err := Headless(ctx, executable, temporaryFolder, "product-print-"); err == nil || !strings.Contains(err.Error(), test.want) {
				t.Errorf("err %v, want %q", err, test.want)
			}

			if entries, _ := os.ReadDir(temporaryFolder); len(entries) != 0 {
				t.Errorf("left behind: %v", entries)
			}
		})
	}
}

// askToClose reports whether the browser was reached.
func TestAskToClose(t *testing.T) {
	t.Parallel()

	fake := newFakeBrowser(t)
	if !askToClose(context.Background(), fake.webSocket) || !fake.called("Browser.close") {
		t.Error("the browser was not asked")
	}

	if askToClose(context.Background(), "ws://127.0.0.1:"+strconv.Itoa(closedPort(t))+"/devtools/browser/x") {
		t.Error("an unreachable browser counted as asked")
	}
}
