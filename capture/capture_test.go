package capture

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/singh-pk/browserfriend/browser"
	"github.com/singh-pk/browserfriend/browser/browsertest"
	"github.com/singh-pk/browserfriend/cdp"
)

// OpenBrowser reports a browser that cannot be started, and opens nothing.
func TestOpenBrowserWithoutABrowser(t *testing.T) {
	t.Parallel()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := l.Addr().(*net.TCPAddr).Port
	l.Close()
	home := t.TempDir()
	c := browser.Config{Name: "the test browser", ProfileDir: filepath.Join(home, "p"), SessionFile: filepath.Join(home, "s"), Port: port, Browser: "no-such-browser", SavePort: func(int) error { return nil }}
	if pg, err := OpenBrowser(context.Background(), c, func(string) bool { return true }, &cdp.Tabs{}); err == nil || pg != nil || !strings.Contains(err.Error(), "Could not find") {
		t.Errorf("no browser: %v %v", pg, err)
	}
	// Without a filter nothing would be kept, or every response would: refused before anything starts.
	if pg, err := OpenBrowser(context.Background(), c, nil, &cdp.Tabs{}); err == nil || pg != nil || !strings.Contains(err.Error(), "filter") {
		t.Errorf("nil keep: %v %v", pg, err)
	}
	if pg, err := OpenTab(context.Background(), "ws://127.0.0.1:1/devtools/browser/x", nil, &cdp.Tabs{}); err == nil || pg != nil || !strings.Contains(err.Error(), "filter") {
		t.Errorf("nil keep on OpenTab: %v %v", pg, err)
	}
}

// The capturing tab against a throwaway headless Chrome (temporary profile, a port Chrome picks) and a
// local page that loads numbered JSON pages as it scrolls. Only the responses the filter keeps
// are captured; a rate-limit status is kept without a body. It touches no real site and no real
// browser profile. Run with BF_CDP_TEST=1.
func TestCaptureInChrome(t *testing.T) {
	t.Parallel()
	browsertest.Require(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.Contains(r.URL.Path, "/feed"):
			w.Header().Set("Content-Type", "application/json")
			var n int
			fmt.Sscan(r.URL.Query().Get("page"), &n)
			fmt.Fprintf(w, `{"page":%d}`, n)
			return
		case r.URL.Path == "/limited":
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusTooManyRequests)
			fmt.Fprint(w, `{"errors":[{"code":88}]}`)
			return
		case r.URL.Path == "/other.json":
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, `{"other":true}`)
			return
		}
		fmt.Fprint(w, `<!doctype html><title>local</title><body style="height:20000px">
<script>
let page = 0, busy = false;
async function more() { if (busy || page > 3) return; busy = true;
  await fetch('/feed?page=' + page++); busy = false; }
more(); fetch('/other.json'); fetch('/limited'); addEventListener('scroll', more);
</script>`)
	}))
	defer srv.Close()

	ws := browsertest.Throwaway(t)
	wsu, _ := url.Parse(ws)
	port, _ := strconv.Atoi(wsu.Port())
	c := browser.Config{Port: port}

	ctx := context.Background()
	keep := func(u string) bool { return strings.Contains(u, "/feed") || strings.HasSuffix(u, "/limited") }
	pg, err := OpenTab(ctx, ws, keep, &cdp.Tabs{})
	if err != nil {
		t.Fatal(err)
	}
	if err := pg.Navigate(ctx, srv.URL+"/"); err != nil {
		t.Fatal(err)
	}
	time.Sleep(time.Second)
	var caps []Captured
	caps = append(caps, pg.Drain()...)
	for i := 0; i < 3; i++ {
		if err := pg.Scroll(ctx, 800, 0.5, 0.5); err != nil {
			t.Fatal(err)
		}
		time.Sleep(700 * time.Millisecond)
		caps = append(caps, pg.Drain()...)
	}
	u, title, err := pg.State(ctx)
	if err != nil || !strings.HasPrefix(u, srv.URL) || title != "local" {
		t.Errorf("state: %q %q %v", u, title, err)
	}
	pages := map[string]bool{}
	limited := 0
	for _, c := range caps {
		switch {
		case strings.Contains(c.URL, "/other.json"):
			t.Errorf("kept a response the filter refused: %s", c.URL)
		case strings.HasSuffix(c.URL, "/limited"):
			if c.Status != 429 || c.Body != nil {
				t.Errorf("rate limit kept as %d with %d bytes", c.Status, len(c.Body))
			}
			limited++
		default:
			pages[string(c.Body)] = true
		}
	}
	if limited != 1 {
		t.Errorf("%d rate-limited responses kept, want 1", limited)
	}
	if len(pages) < 3 {
		t.Fatalf("captured %d pages from %d responses: scrolling or capture is not working", len(pages), len(caps))
	}
	pg.Close()
	// Our tab is gone; the browser keeps running.
	time.Sleep(300 * time.Millisecond)
	if !browser.IsRunning(c).Running {
		t.Fatal("closing the capturing tab stopped the browser")
	}
	res, err := http.Get(browser.URL(c) + "/json/list")
	if err != nil {
		t.Fatal(err)
	}
	list, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if strings.Contains(string(list), srv.URL) {
		t.Fatalf("capturing tab still open: %s", list)
	}
}

// The tab is driven like a person: a click in a field, real keystrokes, clearing it, Enter, a link
// followed and Back. Opened through OpenBrowser on a session's browser that the engine starts. Run
// with BF_CDP_TEST=1.
func TestDriveInChrome(t *testing.T) {
	t.Parallel()
	browsertest.Require(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/next" {
			fmt.Fprint(w, `<!doctype html><title>next</title><p>next page`)
			return
		}
		fmt.Fprint(w, `<!doctype html><title>start</title>
<form onsubmit="document.title = 'sent:' + document.querySelector('#q').value; return false">
<input id="q" style="width:300px;height:30px"></form>
<a id="go" href="/next" style="display:block;width:200px;height:40px">next</a>`)
	}))
	defer srv.Close()

	home := t.TempDir()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := l.Addr().(*net.TCPAddr).Port
	l.Close()
	c := browser.Config{
		Name:        "the test browser",
		ProfileDir:  filepath.Join(home, "chrome-profile"),
		SessionFile: filepath.Join(home, "browser-session"),
		Port:        port,
		Executable:  browsertest.Exe(t),
		SavePort:    func(int) error { return nil },
	}
	t.Cleanup(func() { browser.Close(c) })

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	pg, err := OpenBrowser(ctx, c, func(string) bool { return false }, &cdp.Tabs{})
	if err != nil {
		t.Fatal(err)
	}
	defer pg.Close()
	if err := pg.Navigate(ctx, srv.URL+"/"); err != nil {
		t.Fatal(err)
	}
	if ok, err := pg.ClickCSS(ctx, "#q", 0); err != nil || !ok {
		t.Fatalf("click the field: %v %v", ok, err)
	}
	if err := pg.TypeKeys(ctx, "wrong"); err != nil {
		t.Fatal(err)
	}
	if err := pg.ClearField(ctx); err != nil {
		t.Fatal(err)
	}
	if err := pg.TypeKeys(ctx, "hello"); err != nil {
		t.Fatal(err)
	}
	v, err := pg.EvalJSON(ctx, `JSON.stringify({value: document.querySelector('#q').value})`)
	if err != nil || string(v) != `{"value":"hello"}` {
		t.Fatalf("field holds %s, %v", v, err)
	}
	if err := pg.PressKey(ctx, "Enter"); err != nil {
		t.Fatal(err)
	}
	got, err := pg.WaitJSON(ctx, `JSON.stringify({title: document.title})`, `v => v.title.startsWith('sent:')`)
	if err != nil || string(got) != `{"title":"sent:hello"}` {
		t.Fatalf("form sent: %s %v", got, err)
	}
	from, _, _ := pg.State(ctx)
	if ok, err := pg.ClickCSS(ctx, "#go", 0); err != nil || !ok {
		t.Fatalf("click the link: %v %v", ok, err)
	}
	if !pg.WaitAway(ctx, from) {
		t.Fatal("the link was not followed")
	}
	if u, title, _ := pg.State(ctx); !strings.HasSuffix(u, "/next") || title != "next" {
		t.Fatalf("after the link: %s %s", u, title)
	}
	if err := pg.Back(ctx); err != nil {
		t.Fatal(err)
	}
	if u, _, _ := pg.State(ctx); u != from {
		t.Fatalf("Back went to %s, want %s", u, from)
	}
	if ok, err := pg.ClickWhere(ctx, "input", `e => e.id === 'q'`); err != nil || !ok {
		t.Errorf("ClickWhere the field: %v %v", ok, err)
	}
	if ok, err := pg.ClickCSS(ctx, "#missing", 0); ok || err != nil {
		t.Errorf("a missing element: %v %v", ok, err)
	}
}
