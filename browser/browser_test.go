package browser

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The launch must look like a person opening their browser: none of the flags test tools add.
func TestLaunchArgsHaveNoAutomationFlags(t *testing.T) {
	t.Parallel()
	args := LaunchArgs(Config{Port: 9333, ProfileDir: "/tmp/a-profile"})
	banned := []string{"--enable-automation", "--headless", "--disable-blink-features", "--remote-allow-origins",
		"--disable-extensions", "--disable-popup-blocking", "--disable-default-apps", "--test-type", "--use-mock-keychain", "--password-store=basic",
		"--no-sandbox", "--disable-web-security", "--auto-open-devtools-for-tabs", "--remote-debugging-pipe"}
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

// A throwaway headless browser's profile carries the product's prefix, so the product's own cleanup
// finds what a crash left; without one, or with a path for a prefix, nothing starts.
func TestHeadlessNeedsPrefix(t *testing.T) {
	t.Parallel()
	tmp := t.TempDir()
	exe := filepath.Join(t.TempDir(), "missing-chrome")
	for _, p := range []string{"", "../x-", "a/b-"} {
		if _, _, err := Headless(context.Background(), exe, tmp, p); err == nil || !strings.Contains(err.Error(), "prefix") {
			t.Errorf("prefix %q: %v", p, err)
		}
	}
	if _, _, err := Headless(context.Background(), exe, tmp, "product-print-"); err == nil {
		t.Error("a missing browser started")
	}
	if entries, _ := os.ReadDir(tmp); len(entries) != 0 {
		t.Errorf("left behind: %v", entries)
	}
}
