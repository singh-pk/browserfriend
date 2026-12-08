// Package browsertest starts a throwaway headless Chrome for tests that drive a real browser. Those tests
// run only when BF_CDP_TEST=1 (see Require); BF_CHROME picks the Chrome binary. It is
// imported only by tests.
package browsertest

import (
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"testing"

	"github.com/singh-pk/browserfriend/browser"
)

// Require skips the test unless BF_CDP_TEST=1: it drives a real Chrome.
func Require(t testing.TB) {
	t.Helper()

	if os.Getenv("BF_CDP_TEST") != "1" {
		t.Skip("set BF_CDP_TEST=1 to run against a throwaway headless Chrome")
	}
}

// Chrome is the installed Chrome to test with: $BF_CHROME when set, else the one browser.Find
// finds. The test is skipped when there is none.
func Chrome(t testing.TB) string {
	t.Helper()

	executable := os.Getenv("BF_CHROME")
	if executable == "" {
		executable = browser.Find(browser.Config{})
	}

	if executable == "" {
		t.Skip("no Chrome found")
	}

	return executable
}

// Throwaway starts a throwaway headless Chrome (browser.Headless) for tests that need only a browser to
// drive, and returns its debugging websocket. It is closed when the test ends, and the cleanup waits
// until it and its helpers are gone; the test is skipped when no Chrome is installed.
func Throwaway(t testing.TB) string {
	t.Helper()

	webSocket, stop, err := browser.Headless(Chrome(t))
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(stop)

	return webSocket
}

// FakeBrowser writes a stand-in for the browser executable that starts the installed Chrome headless with the
// arguments it is given, for tests that launch through browser.Ensure. The test is skipped when no
// Chrome is installed.
func FakeBrowser(t testing.TB) string {
	t.Helper()

	if runtime.GOOS == "windows" {
		t.Skip("a shell script stands in for the browser")
	}

	executable := Chrome(t)
	path := filepath.Join(t.TempDir(), "chrome")

	script := "#!/bin/sh\nexec " + strconv.Quote(executable) + " --headless=new \"$@\"\n"
	if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}

	return path
}
