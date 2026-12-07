package cdp

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/singh-pk/browserfriend/chromeproc/chrometest"
)

// findChrome finds a Chrome to test against: $BF_CHROME, else the usual install places.
func findChrome() string {
	if p := os.Getenv("BF_CHROME"); p != "" {
		return p
	}
	for _, p := range []string{"/Applications/Google Chrome.app/Contents/MacOS/Google Chrome", "/usr/bin/google-chrome", "/usr/bin/chromium", "/usr/bin/chromium-browser"} {
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	if p, err := exec.LookPath("chrome"); err == nil {
		return p
	}
	return ""
}

// headless starts a throwaway headless Chrome (temporary profile, free port) and connects to it.
func headless(t *testing.T) *Browser {
	t.Helper()
	if os.Getenv("BF_CDP_TEST") != "1" {
		t.Skip("set BF_CDP_TEST=1 to run against a throwaway headless Chrome")
	}
	exe := findChrome()
	if exe == "" {
		t.Skip("no Chrome found")
	}
	// Port 0: Chrome picks a free port and says which on stderr ("DevTools listening on ws://..."), so
	// nothing polls.
	dir := t.TempDir()
	cmd := exec.Command(exe, "--headless=new", "--remote-debugging-port=0", "--user-data-dir="+dir, "--no-first-run", "--no-default-browser-check", "about:blank")
	stderr, err := cmd.StderrPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := chrometest.Start(t, cmd, dir); err != nil {
		t.Fatal(err)
	}
	ready := make(chan string, 1)
	go func() {
		sc := bufio.NewScanner(stderr)
		for sc.Scan() {
			if _, ws, ok := strings.Cut(sc.Text(), "DevTools listening on "); ok {
				ready <- strings.TrimSpace(ws)
				break
			}
		}
		close(ready)
		io.Copy(io.Discard, stderr) // keep draining so Chrome never blocks on a full pipe
	}()
	ws, ok := <-ready // Chrome either prints the line or exits, which closes the pipe
	if !ok {
		t.Fatal("headless Chrome exited before its debugging port opened")
	}
	b, err := Connect(context.Background(), ws, &Tabs{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { b.Close() })
	return b
}

func TestRuntimeProbe(t *testing.T) {
	t.Parallel()
	b := headless(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	tab, err := b.NewTab(ctx, false)
	if err != nil {
		t.Fatal(err)
	}
	defer tab.Close(ctx)
	if w, err := tab.RuntimeWatched(ctx); err != nil || w {
		t.Fatalf("engine tab looks watched: %v %v", w, err)
	}
	// Our isolated world is invisible to the page's scripts.
	if err := tab.Eval(ctx, `window.__imMarker = 1`, nil); err != nil {
		t.Fatal(err)
	}
	if v, err := tab.MainWorld(ctx, `done(typeof window.__imMarker)`); err != nil || v != "undefined" {
		t.Fatalf("page sees the isolated world: %q %v", v, err)
	}
	// A second client that turns Runtime on, as automation libraries do, is detected.
	var att struct {
		SessionID string `json:"sessionId"`
	}
	if err := b.Call(ctx, "Target.attachToTarget", map[string]any{"targetId": tab.TargetID, "flatten": true}, &att); err != nil {
		t.Fatal(err)
	}
	if err := b.call(ctx, sessionID(att.SessionID), "Runtime.enable", nil, nil); err != nil {
		t.Fatal(err)
	}
	if w, err := tab.RuntimeWatched(ctx); err != nil || !w {
		t.Fatalf("Runtime.enable by another client not detected: %v %v", w, err)
	}
}

func TestTypeAndClick(t *testing.T) {
	t.Parallel()
	b := headless(t)
	b.SetTiming(Timing{Pace: 0, InputAckMs: 8000})
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	tab, err := b.NewTab(ctx, false)
	if err != nil {
		t.Fatal(err)
	}
	defer tab.Close(ctx)
	page := `<title>f</title><input id=a style="position:absolute;left:20px;top:20px;width:300px;height:30px">
<button id=b style="position:absolute;left:20px;top:80px;width:100px;height:30px" onclick="this.textContent='clicked:'+event.isTrusted">go</button>
<script>document.getElementById('a').addEventListener('keydown', e => { if (e.isTrusted) document.title = 'trusted' })</script>`
	if err := tab.Navigate(ctx, "data:text/html,"+url.PathEscape(page)); err != nil {
		t.Fatal(err)
	}
	if err := tab.Click(ctx, 100, 35); err != nil {
		t.Fatal(err)
	}
	want := `Hi, I'm Ana (é ₹) — "ok" 100%`
	if err := tab.Type(ctx, want); err != nil {
		t.Fatal(err)
	}
	var got []string
	if err := tab.Eval(ctx, `[document.getElementById('a').value, document.title]`, &got); err != nil {
		t.Fatal(err)
	}
	if got[0] != want || got[1] != "trusted" {
		t.Fatalf("typed %q (title %q), want %q", got[0], got[1], want)
	}
	if err := tab.SelectAll(ctx); err != nil {
		t.Fatal(err)
	}
	if err := tab.Press(ctx, "Backspace"); err != nil {
		t.Fatal(err)
	}
	if err := tab.Click(ctx, 60, 95); err != nil {
		t.Fatal(err)
	}
	if err := tab.Eval(ctx, `[document.getElementById('a').value, document.getElementById('b').textContent]`, &got); err != nil {
		t.Fatal(err)
	}
	if got[0] != "" || got[1] != "clicked:true" {
		t.Fatalf("after clear and click: %q", got)
	}
}

// Open returns once the document can be read, without waiting for a resource that holds load back.
func TestOpenDoesNotWaitForLoad(t *testing.T) {
	t.Parallel()
	b := headless(t)
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/slow.png" {
			select { // an ad or tracker that answers late
			case <-release:
			case <-r.Context().Done():
			}
			return
		}
		fmt.Fprint(w, `<title>t</title><h1 id=h>ready</h1><img src="/slow.png">`)
	}))
	defer srv.Close()
	defer close(release)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	tab, err := b.NewTab(ctx, false)
	if err != nil {
		t.Fatal(err)
	}
	defer tab.Close(ctx)
	start := time.Now()
	if err := tab.Open(ctx, srv.URL+"/"); err != nil {
		t.Fatal(err)
	}
	if d := time.Since(start); d > 5*time.Second {
		t.Errorf("Open waited %v for a page whose load never fires", d)
	}
	var h string
	if err := tab.Eval(ctx, `document.getElementById('h').textContent`, &h); err != nil || h != "ready" {
		t.Errorf("document not readable after Open: %q %v", h, err)
	}
	// Navigate, by contrast, waits for load: here until its bound.
	nctx, ncancel := context.WithTimeout(ctx, 1500*time.Millisecond)
	defer ncancel()
	start = time.Now()
	tab.Navigate(nctx, srv.URL+"/again")
	if d := time.Since(start); d < time.Second {
		t.Errorf("Navigate returned after %v: the slow resource did not hold load back, so this test proves nothing", d)
	}
}

// ScrollEnd answers in a background tab, where Chrome draws no frames, and on a page with nothing
// scrolling.
func TestScrollEndBackgroundTab(t *testing.T) {
	t.Parallel()
	b := headless(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	for _, bg := range []bool{false, true} {
		tab, err := b.NewTab(ctx, bg)
		if err != nil {
			t.Fatal(err)
		}
		tab.Navigate(ctx, "data:text/html,"+url.PathEscape(`<div style="height:5000px">tall</div>`))
		start := time.Now()
		if err := tab.ScrollEnd(ctx); err != nil {
			t.Fatal(err)
		}
		if d := time.Since(start); d > time.Duration(scrollMaxMS+500)*time.Millisecond {
			t.Errorf("background %v: ScrollEnd took %v", bg, d)
		}
		tab.Close(ctx)
	}
}
