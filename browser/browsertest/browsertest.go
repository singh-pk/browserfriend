// Package browsertest starts a throwaway headless Chrome for tests that drive a real browser. Those tests
// run only when BF_CDP_TEST=1 (see Require); BF_CHROME picks the Chrome binary. FakeBrowser stands in
// for a browser executable, EvalIn acts in a tab as the person would, and Pages lists a browser's tabs.
// It is imported only by tests.
package browsertest

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/chromedp/cdproto/target"
	"github.com/singh-pk/browserfriend/browser"
	"github.com/singh-pk/browserfriend/cdp"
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

// FakeBrowser writes a stand-in for the browser executable that starts the installed Chrome headless with
// flags and the arguments it is given, for tests that launch through browser.Ensure (such as with
// --host-resolver-rules to send a site's traffic to a test server). The test is skipped when no Chrome
// is installed.
func FakeBrowser(t testing.TB, flags ...string) string {
	t.Helper()

	if runtime.GOOS == "windows" {
		t.Skip("a shell script stands in for the browser")
	}

	executable := Chrome(t)
	path := filepath.Join(t.TempDir(), "chrome")

	words := []string{"exec", shellQuote(executable), "--headless=new"}
	for _, flag := range flags {
		words = append(words, shellQuote(flag))
	}

	script := "#!/bin/sh\n" + strings.Join(words, " ") + ` "$@"` + "\n"
	if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}

	return path
}

// shellQuote is word as one sh word, taken literally.
func shellQuote(word string) string {
	return "'" + strings.ReplaceAll(word, "'", `'\''`) + "'"
}

// EvalIn runs script in tab tabID of the browser at webSocket on a connection of its own, as the person
// would act in the page while the code under test drives it.
func EvalIn(webSocket, tabID, script string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	connection, err := cdp.Connect(ctx, webSocket, &cdp.Tabs{})
	if err != nil {
		return err
	}
	defer connection.Close() // ends the tab's session too

	tab, err := connection.Attach(ctx, target.ID(tabID))
	if err != nil {
		return err
	}

	return tab.Eval(ctx, script, nil)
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
