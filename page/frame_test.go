package page

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"

	"github.com/singh-pk/browserfriend/browser/browsertest"
)

// framesSite serves a page with a form in a closed shadow root and a frame from another site (localhost
// and 127.0.0.1 are different sites, so Chrome runs the frame in a process of its own). The frame keeps
// its button in a closed shadow root and holds a frame of its own origin.
func framesSite(t *testing.T) string {
	t.Helper()

	inner := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/nested" {
			fmt.Fprint(w, `<!doctype html><p>Nested words</p>`)
			return
		}

		fmt.Fprint(w, `<!doctype html><body style="margin:0"><p id="state">Framed status</p><input id="name" placeholder="Frame name"><div id="host"></div>
<iframe src="/nested" width="200" height="60"></iframe>
<script>const root = host.attachShadow({mode: "closed"}); root.innerHTML = '<button id="go">Frame go</button>';
root.getElementById("go").onclick = () => { state.textContent = "Frame clicked " + document.getElementById("name").value; };</script></body>`)
	}))
	t.Cleanup(inner.Close)

	other := strings.Replace(inner.URL, "127.0.0.1", "localhost", 1)
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `<!doctype html><h1>Top</h1><p id="out">Top status</p><div id="host"></div>
<iframe src="%s/" width="500" height="260"></iframe>
<script>const root = host.attachShadow({mode: "closed"}); root.innerHTML = '<p>Closed words</p><button id="send">Closed send</button>';
root.getElementById("send").onclick = () => { out.textContent = "Top clicked"; };</script>`, other)
	}))
	t.Cleanup(site.Close)

	return site.URL
}

// ref finds the ref of the control named name in a snapshot's text.
func refOf(t *testing.T, text, name string) string {
	t.Helper()

	match := regexp.MustCompile(regexp.QuoteMeta(name) + `[^\]]*\]\(([^) ]+)`).FindStringSubmatch(text)
	if match == nil {
		t.Fatalf("no %q in the snapshot:\n%s", name, text)
	}

	return match[1]
}

// A snapshot reads closed shadow roots and frames from another site in place, and refs reach into
// them: a click lands, typing goes into the frame's field. Run with BF_CDP_TEST=1.
func TestFramesAndClosedRootsInChrome(t *testing.T) {
	t.Parallel()
	browsertest.Require(t)

	ctx, tab := chromeTab(t)
	if err := tab.Open(ctx, framesSite(t)); err != nil {
		t.Fatal(err)
	}

	tab.Settle(ctx, 500e6)

	text := snapshotText(ctx, t, tab)
	for _, want := range []string{"Closed words", "Framed status", "Nested words"} {
		if !strings.Contains(text, want) {
			t.Fatalf("snapshot misses %q:\n%s", want, text)
		}
	}

	send := refOf(t, text, "Closed send")
	if strings.Contains(send, ".") {
		t.Fatalf("a control of the page itself has ref %s", send)
	}

	if err := ClickRef(ctx, tab, send); err != nil {
		t.Fatalf("ClickRef in a closed root: %v", err)
	}

	field, button := refOf(t, text, "Frame name"), refOf(t, text, "Frame go")
	if !strings.Contains(field, ".") || !strings.Contains(button, ".") {
		t.Fatalf("frame refs %s, %s do not name their frame", field, button)
	}

	if err := ClickRef(ctx, tab, field); err != nil {
		t.Fatalf("ClickRef on the frame's field: %v", err)
	}

	if err := tab.Type(ctx, "Ada"); err != nil {
		t.Fatal(err)
	}

	if err := ClickRef(ctx, tab, button); err != nil {
		t.Fatalf("ClickRef on the frame's button: %v", err)
	}

	text = snapshotText(ctx, t, tab)
	for _, want := range []string{"Top clicked", "Frame clicked Ada"} {
		if !strings.Contains(text, want) {
			t.Errorf("after the clicks the snapshot misses %q:\n%s", want, text)
		}
	}

	if _, _, err := Resolve(ctx, tab, "e999.e1"); err == nil {
		t.Error("Resolve found a frame for a ref that is not there")
	}
}

func snapshotText(ctx context.Context, t *testing.T, tab Tab) string {
	t.Helper()

	snapshot, err := TakeSnapshot(ctx, tab, true)
	if err != nil {
		t.Fatal(err)
	}

	return snapshot.Text(false)
}

// A captcha that asks for a checkbox (its frame's address names challenges.cloudflare here, as
// Turnstile's does), in a closed shadow root, its box a see-through input its label draws: the snapshot
// says a captcha shows either way, and reads its frame, checkbox and all, only with Checkboxes. A
// puzzle's frame is never read. Run with BF_CDP_TEST=1.
func TestCaptchaCheckboxInChrome(t *testing.T) {
	t.Parallel()
	browsertest.Require(t)

	widget := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `<!doctype html><body><p id="state">Waiting</p></body><script>const root = document.body.attachShadow({mode: "closed"});
root.innerHTML = '<label><input type="checkbox" style="opacity:0;width:24px;height:24px"><span>Verify you are human</span></label><p>Puzzle words</p>';
root.querySelector("input").onchange = () => { root.querySelector("span").textContent = "Success"; };</script>`)
	}))
	t.Cleanup(widget.Close)

	other := strings.Replace(widget.URL, "127.0.0.1", "localhost", 1)
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `<!doctype html><h1>Sign up</h1><div id="host"></div>
<iframe src="%s/?recaptcha/api2/bframe" width="300" height="100"></iframe>
<script>host.attachShadow({mode: "closed"}).innerHTML = '<iframe src="%s/?challenges.cloudflare" width="300" height="65"></iframe>';</script>`, other, other)
	}))
	t.Cleanup(site.Close)

	ctx, tab := chromeTab(t)
	if err := tab.Open(ctx, site.URL); err != nil {
		t.Fatal(err)
	}

	tab.Settle(ctx, 500e6)

	person, err := Read(ctx, tab, Options{Full: true})
	if err != nil {
		t.Fatal(err)
	}

	if text := person.Text(false); !person.Captcha || strings.Contains(text, "Verify") || strings.Contains(text, "Puzzle") {
		t.Fatalf("without Checkboxes, captcha %v and:\n%s", person.Captcha, text)
	}

	snapshot, err := Read(ctx, tab, Options{Full: true, Checkboxes: true})
	if err != nil {
		t.Fatal(err)
	}

	text := snapshot.Text(false)
	if !snapshot.Captcha || strings.Count(text, "Puzzle words") != 1 {
		t.Fatalf("with Checkboxes, captcha %v and (the checkbox frame read, the puzzle frame not):\n%s", snapshot.Captcha, text)
	}

	if err := ClickRef(ctx, tab, refOf(t, text, "checkbox: Verify you are human")); err != nil {
		t.Fatalf("ClickRef on the checkbox: %v", err)
	}

	if snapshot, err = Read(ctx, tab, Options{Full: true, Checkboxes: true}); err != nil || !strings.Contains(snapshot.Text(false), "Success") {
		t.Errorf("after the click (%v):\n%s", err, snapshot.Text(false))
	}
}
