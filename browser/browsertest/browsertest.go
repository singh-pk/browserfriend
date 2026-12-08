// Package browsertest starts a throwaway headless Chrome for tests that drive a real browser. Those tests
// run only when BF_CDP_TEST=1 (see Require); BF_CHROME picks the Chrome binary. It is
// imported only by tests.
package browsertest

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"testing"
	"time"

	"github.com/singh-pk/browserfriend/browser"
	"github.com/singh-pk/browserfriend/cdp"
	"github.com/singh-pk/browserfriend/internal/proc/proctest"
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

// Throwaway starts Chrome the way package browser does (browser.LaunchArgs, so background tabs are not
// throttled), headless, on port 0 and with a temporary profile, for tests that need only a browser to
// drive. It returns the debugging websocket. Chrome and its helpers are killed when the test ends, and
// the cleanup waits until they are gone; the test is skipped when no Chrome is installed.
func Throwaway(t testing.TB) string {
	t.Helper()

	executable := Chrome(t)
	profile := t.TempDir()
	// Port 0: Chrome picks a free port and says which on stderr.
	args := append(browser.LaunchArgs(browser.Config{ProfileDir: profile}), "--headless=new", "--window-size=1200,800")
	command := exec.Command(executable, append(args, "about:blank")...)

	stderr, err := command.StderrPipe()
	if err != nil {
		t.Fatal(err)
	}

	if err := proctest.Start(t, command, profile); err != nil {
		t.Fatal(err)
	}

	webSocket, ok := <-browser.ReadDevToolsURL(stderr)
	if !ok {
		t.Fatal("Chrome exited before its debugging port opened")
	}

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

// Pages lists the page tabs of the browser at webSocket (id -> URL).
func Pages(webSocket string) (map[string]string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	connection, err := cdp.Connect(ctx, webSocket, &cdp.Tabs{})
	if err != nil {
		return nil, err
	}
	defer connection.Close()

	var result struct {
		TargetInfos []struct {
			ID   string `json:"targetId"`
			Type string `json:"type"`
			URL  string `json:"url"`
		} `json:"targetInfos"`
	}
	if err := connection.Call(ctx, "Target.getTargets", map[string]any{}, &result); err != nil {
		return nil, err
	}

	pages := map[string]string{}

	for _, target := range result.TargetInfos {
		if target.Type == "page" {
			pages[target.ID] = target.URL
		}
	}

	return pages, nil
}
