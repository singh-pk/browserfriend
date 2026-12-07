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
	tmp := t.TempDir()
	exe := filepath.Join(t.TempDir(), "missing-chrome")
	for _, p := range []string{"", "../x-", "a/b-", `a\b-`} {
		if _, _, err := Headless(context.Background(), exe, tmp, p); err == nil || !strings.Contains(err.Error(), "prefix") {
			t.Errorf("prefix %q: %v", p, err)
		}
	}
	if _, _, err := Headless(context.Background(), exe, "", "product-print-"); err == nil || !strings.Contains(err.Error(), "temporary folder") {
		t.Errorf("no temporary folder: %v", err)
	}
	if _, _, err := Headless(context.Background(), exe, filepath.Join(tmp, "missing"), "product-print-"); err == nil {
		t.Error("started in a temporary folder that does not exist")
	}
	if _, _, err := Headless(context.Background(), exe, tmp, "product-print-"); err == nil {
		t.Error("a missing browser started")
	}
	if entries, _ := os.ReadDir(tmp); len(entries) != 0 {
		t.Errorf("left behind: %v", entries)
	}
}

// The browser starts headless on a profile of its own in tmp and hands over its address; stop asks it
// to close, removes the profile, and is safe to call twice.
func TestHeadlessStartsAndStops(t *testing.T) {
	t.Parallel()
	f := newFakeBrowser(t)
	tmp := t.TempDir()
	exe := fakeExe(t, `echo "$@" > "$(dirname "$0")/args"; echo "DevTools listening on `+f.ws+`" >&2`)
	ws, stop, err := Headless(context.Background(), exe, tmp, "product-print-")
	if err != nil || ws != f.ws {
		t.Fatalf("headless: %q %v", ws, err)
	}
	entries, _ := os.ReadDir(tmp)
	if len(entries) != 1 || !strings.HasPrefix(entries[0].Name(), "product-print-") {
		t.Fatalf("profile: %v", entries)
	}
	args, _ := os.ReadFile(filepath.Join(filepath.Dir(exe), "args"))
	for _, want := range []string{"--headless=new", "--remote-debugging-port=0", "--remote-debugging-address=127.0.0.1", "--user-data-dir=" + filepath.Join(tmp, entries[0].Name())} {
		if !strings.Contains(string(args), want) {
			t.Errorf("started without %s: %s", want, args)
		}
	}
	stop()
	stop()
	if !f.called("Browser.close") {
		t.Error("not asked to close")
	}
	if entries, _ := os.ReadDir(tmp); len(entries) != 0 {
		t.Errorf("left behind: %v", entries)
	}
}

// A browser that exits, or never opens its port before ctx ends, fails the start and leaves no
// profile behind.
func TestHeadlessFails(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name, script, want string
		wait               time.Duration
	}{
		{"exits", `echo "no debugging" >&2; exit 3`, "exited before its debugging port opened", time.Minute},
		{"never answers", `exec sleep 60`, "did not open its debugging port", 100 * time.Millisecond},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			tmp := t.TempDir()
			exe := fakeExe(t, c.script)
			ctx, cancel := context.WithTimeout(context.Background(), c.wait)
			defer cancel()
			if _, _, err := Headless(ctx, exe, tmp, "product-print-"); err == nil || !strings.Contains(err.Error(), c.want) {
				t.Errorf("err %v, want %q", err, c.want)
			}
			if entries, _ := os.ReadDir(tmp); len(entries) != 0 {
				t.Errorf("left behind: %v", entries)
			}
		})
	}
}

// askToClose reports whether the browser was reached.
func TestAskToClose(t *testing.T) {
	t.Parallel()
	f := newFakeBrowser(t)
	if !askToClose(context.Background(), f.ws) || !f.called("Browser.close") {
		t.Error("the browser was not asked")
	}
	if askToClose(context.Background(), "ws://127.0.0.1:"+strconv.Itoa(closedPort(t))+"/devtools/browser/x") {
		t.Error("an unreachable browser counted as asked")
	}
}
