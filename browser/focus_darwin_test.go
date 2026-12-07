package browser_test

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/singh-pk/browserfriend/browser"
	"github.com/singh-pk/browserfriend/browser/browsertest"
	"github.com/singh-pk/browserfriend/cdp"
)

// frontApp is the app macOS has active (the one taking keystrokes): its process serial number and name.
func frontApp() (asn, name string) {
	out, err := exec.Command("lsappinfo", "front").Output()
	if err != nil {
		return "", ""
	}
	asn = strings.TrimSpace(string(out))
	info, _ := exec.Command("lsappinfo", "info", "-only", "name", asn).Output()
	return asn, strings.SplitN(strings.TrimSpace(string(info)), "\n", 2)[0]
}

// watchFront records every app other than the one in front at the start that becomes active, checking
// without pause until stop is closed. An app is told apart by its process, so the person's own Chrome
// in front is no different from any other app.
func watchFront(start string, stop <-chan struct{}) <-chan []string {
	done := make(chan []string, 1)
	go func() {
		var took []string
		for {
			select {
			case <-stop:
				done <- took
				return
			default:
			}
			if asn, name := frontApp(); asn != "" && asn != start && (len(took) == 0 || took[len(took)-1] != name) {
				took = append(took, name)
			}
		}
	}()
	return done
}

// until checks cond until it holds, for at most 15 s (each check takes a moment by itself).
func until(t *testing.T, what string, cond func() bool) {
	t.Helper()
	for deadline := time.Now().Add(15 * time.Second); !cond(); {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
	}
}

// The real, visible Chrome launched and driven by the engine never becomes the active app (the one
// taking the person's keystrokes): not at launch, not when tabs and windows open, not when a click in a
// page opens a popup or a new tab. Each step waits until Chrome has done it (its pages are listed),
// then asks macOS which app is active. It opens real windows on the screen, so it runs only when
// asked: BF_FOCUS_TEST=1, on macOS, with another app in front:
// BF_FOCUS_TEST=1 go test -run TestNeverTakesFocus ./browser.
// serial: asks macOS which app is in front, which anything else starting a browser at the same time could change
func TestNeverTakesFocus(t *testing.T) {
	if os.Getenv("BF_FOCUS_TEST") != "1" {
		t.Skip("set BF_FOCUS_TEST=1 to open real Chrome windows and check the active app")
	}
	home := t.TempDir()
	cfg := browser.Config{
		Name:        "the test browser",
		ProfileDir:  filepath.Join(home, "chrome-profile"),
		SessionFile: filepath.Join(home, "browser-session"),
		Port:        freePort(t),
		Executable:  browsertest.Chrome(t), // the real installed browser, with a window
		SavePort:    func(int) error { return nil },
	}
	t.Cleanup(func() { browser.Close(cfg) })
	front, name := frontApp()
	if front == "" {
		t.Skip("lsappinfo could not say which app is active")
	}
	stop := make(chan struct{})
	took := watchFront(front, stop)
	defer func() {
		close(stop)
		if apps := <-took; len(apps) > 0 {
			t.Errorf("became the active app while %s was in front: %v", name, apps)
		}
	}()
	still := func(step string) {
		t.Helper()
		if asn, now := frontApp(); asn != front {
			t.Errorf("%s made %s the active app (was %s)", step, now, name)
		}
	}

	ws, err := browser.Ensure(cfg)
	if err != nil {
		t.Fatal(err)
	}
	still("launching the browser")
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	b, err := cdp.Connect(ctx, ws, &cdp.Tabs{})
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	pages := func() int { return len(must(browsertest.Pages(ws))) }
	tab, err := b.NewPage(ctx)
	if err != nil {
		t.Fatal(err)
	}
	until(t, "the first page", func() bool { return pages() == 1 })
	still("opening a tab with no window open")
	if _, err := b.NewPage(ctx); err != nil {
		t.Fatal(err)
	}
	until(t, "the second page", func() bool { return pages() == 2 })
	still("opening a second page (its own window)")
	n := pages()
	if r := browser.Start(cfg, []string{"about:blank#signin"}, &cdp.Tabs{}); !r.OK {
		t.Fatal(r.Message)
	}
	until(t, "the person's page", func() bool { return pages() == n+1 })
	still("opening a page for the person")
	b.SetTiming(cdp.Timing{Pace: 0, InputAckMs: 8000})
	for _, page := range []string{
		`<button onclick="window.open('about:blank','p','popup,width=300,height=300')" style="width:400px;height:400px">x</button>`,
		`<a href="about:blank" target="_blank" style="display:block;width:400px;height:400px">x</a>`,
	} {
		if err := tab.Navigate(ctx, "data:text/html,"+page); err != nil {
			t.Fatal(err)
		}
		n := pages()
		if err := tab.Click(ctx, 100, 100); err != nil {
			t.Fatal(err)
		}
		until(t, "the page the click opens", func() bool { return pages() == n+1 })
		still("a click that opens " + page[:10])
	}
	// A window can take focus a moment after it appears: keep watching a little after the last step.
	for end := time.Now().Add(3 * time.Second); time.Now().Before(end); {
		frontApp()
	}
	still("the moments after")
}

func must[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}
