// Package browsertest starts a throwaway headless Chrome for tests that drive a real browser. Those tests
// run only when BF_CDP_TEST=1 (see Require); BF_CHROME picks the Chrome binary. It is
// imported only by tests.
package browsertest

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/chromedp/cdproto/target"

	"github.com/singh-pk/browserfriend/browser"
	"github.com/singh-pk/browserfriend/cdp"
	"github.com/singh-pk/browserfriend/chromeproc/chrometest"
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
	exe := os.Getenv("BF_CHROME")
	if exe == "" {
		exe = browser.Find(browser.Config{})
	}
	if exe == "" {
		t.Skip("no Chrome found")
	}
	return exe
}

// Headless starts Chrome the way the engine does (browser.LaunchArgs, so background tabs are not
// throttled), headless and on port 0, with dir as its profile and the extra flags given. It waits until
// Chrome has written dir/DevToolsActivePort (which browser.CheckOwned reads) and returns the debugging
// port. Chrome and its helpers are killed when the test ends, and the cleanup waits until they are gone;
// the test is skipped when no Chrome is installed.
func Headless(t testing.TB, dir string, flags ...string) int {
	t.Helper()
	ws := launch(t, dir, flags)
	u, err := url.Parse(ws)
	if err != nil {
		t.Fatal(err)
	}
	port, _ := strconv.Atoi(u.Port())
	// Chrome prints the line a moment before it writes DevToolsActivePort, and says nothing when it has.
	want := strconv.Itoa(port) + "\n"
	for deadline := time.Now().Add(10 * time.Second); ; {
		if b, err := os.ReadFile(filepath.Join(dir, "DevToolsActivePort")); err == nil && strings.HasPrefix(string(b), want) {
			return port
		}
		if time.Now().After(deadline) {
			t.Fatal("Chrome did not write DevToolsActivePort")
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// Throwaway is Headless with a temporary profile, for tests that need only a browser to drive. It
// returns the debugging websocket.
func Throwaway(t testing.TB, flags ...string) string {
	t.Helper()
	return launch(t, t.TempDir(), flags)
}

func launch(t testing.TB, dir string, flags []string) string {
	t.Helper()
	exe := Chrome(t)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	// Port 0: Chrome picks a free port and says which on stderr.
	args := append(browser.LaunchArgs(browser.Config{ProfileDir: dir}), "--headless=new", "--window-size=1200,800")
	cmd := exec.Command(exe, append(append(args, flags...), "about:blank")...)
	stderr, err := cmd.StderrPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := chrometest.Start(t, cmd, dir); err != nil {
		t.Fatal(err)
	}
	ws, ok := <-browser.ReadDevToolsURL(stderr)
	if !ok {
		t.Fatal("Chrome exited before its debugging port opened")
	}
	return ws
}

// Exe writes a stand-in for the browser executable that starts the installed Chrome headless with the
// arguments it is given, for tests that launch through the engine's own code (browser.Start). The test
// is skipped when no Chrome is installed.
func Exe(t testing.TB) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("a shell script stands in for the browser")
	}
	exe := Chrome(t)
	path := filepath.Join(t.TempDir(), "chrome")
	script := "#!/bin/sh\nexec " + strconv.Quote(exe) + " --headless=new \"$@\"\n"
	if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

// EvalIn runs script in a tab of the browser at ws, on a connection of its own: the test playing the
// person, like a hand on the mouse.
func EvalIn(ws, tabID, script string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	b, err := cdp.Connect(ctx, ws, &cdp.Tabs{})
	if err != nil {
		return err
	}
	defer b.Close()
	tab, err := b.Attach(ctx, target.ID(tabID))
	if err != nil {
		return fmt.Errorf("tab %s: %w", tabID, err)
	}
	defer tab.Detach(ctx)
	return tab.Eval(ctx, script, nil)
}

// Pages lists the page tabs of the browser at ws (id -> URL).
func Pages(ws string) (map[string]string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	b, err := cdp.Connect(ctx, ws, &cdp.Tabs{})
	if err != nil {
		return nil, err
	}
	defer b.Close()
	return b.Pages(ctx)
}
