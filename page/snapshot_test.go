package page

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/singh-pk/browserfriend/browser/browsertest"
	"github.com/singh-pk/browserfriend/cdp"
)

// A snapshot as snapshot.js returns it reads as lines of text with each control in brackets: links
// without their role, and their target only when asked for.
func TestSnapshotText(t *testing.T) {
	t.Parallel()

	var snapshot Snapshot

	err := json.Unmarshal([]byte(`{"lines": [
		["Go ", {"ref": "e1", "role": "link", "name": "About", "href": "/about"}, " now"],
		[{"ref": "e2", "role": "textbox", "name": "Name", "value": "say \"hi\"", "state": "disabled"}],
		[{"ref": "e3", "role": "link", "name": "Bare"}]
	]}`), &snapshot)
	if err != nil {
		t.Fatal(err)
	}

	want := "Go [About](e1) now\n[textbox: Name = \"say \\\"hi\\\"\" (disabled)](e2)\n[Bare](e3)\n"
	if got := snapshot.Text(false); got != want {
		t.Errorf("Text(false) =\n%s\nwant\n%s", got, want)
	}

	if got := snapshot.Text(true); !strings.HasPrefix(got, "Go [About](e1 /about) now\n") || !strings.HasSuffix(got, "[Bare](e3)\n") {
		t.Errorf("Text(true) =\n%s", got)
	}
}

var update = flag.Bool("update", false, "rewrite testdata/*.golden from what the snapshot reads now")

// Each testdata/<name>.html, read in a real Chrome, gives testdata/<name>.golden: the viewport without
// links, then the whole page with them. Run with BF_CDP_TEST=1; -update rewrites the goldens.
func TestSnapshotGolden(t *testing.T) {
	t.Parallel()
	browsertest.Require(t)
	ctx, tab := chromeTab(t)

	site := httptest.NewServer(http.FileServer(http.Dir("testdata")))
	defer site.Close()

	pages, err := filepath.Glob("testdata/*.html")
	if err != nil || len(pages) == 0 {
		t.Fatalf("no fixtures: %v", err)
	}

	for _, file := range pages {
		name := strings.TrimSuffix(filepath.Base(file), ".html")
		t.Run(name, func(t *testing.T) {
			if err := tab.Open(ctx, site.URL+"/"+name+".html"); err != nil {
				t.Fatal(err)
			}

			if _, err := tab.WaitFor(ctx, `document.readyState === "complete"`); err != nil {
				t.Fatal(err)
			}

			// The server's port changes from run to run.
			got := strings.ReplaceAll(readBoth(ctx, t, tab), site.URL, "http://test")

			golden := filepath.Join("testdata", name+".golden")
			if *update {
				if err := os.WriteFile(golden, []byte(got), 0o644); err != nil {
					t.Fatal(err)
				}

				return
			}

			want, err := os.ReadFile(golden)
			if err != nil {
				t.Fatal(err)
			}

			if got != string(want) {
				t.Errorf("%s differs (rerun with -update if the change is meant):\n--- got\n%s--- want\n%s", golden, got, want)
			}
		})
	}
}

// readBoth is the page in the tab read the two ways a model asks for it: the viewport, then all of it.
func readBoth(ctx context.Context, t *testing.T, tab *cdp.Tab) string {
	t.Helper()

	var builder strings.Builder

	for _, full := range []bool{false, true} {
		snapshot, err := TakeSnapshot(ctx, tab, full)
		if err != nil {
			t.Fatal(err)
		}

		fmt.Fprintf(&builder, "== full %v: url %s, title %q, captcha %v, more %v\n%s", full, snapshot.URL, snapshot.Title, snapshot.Captcha, snapshot.More, snapshot.Text(full))
	}

	return builder.String()
}

// In Query, el(ref) is the element of a ref and ref(el) the ref of an element, each the other's way
// back; in QueryIn they carry the frame's prefix. A ref that is gone, or in a frame, is null. Run with
// BF_CDP_TEST=1.
func TestQueryElInChrome(t *testing.T) {
	t.Parallel()
	browsertest.Require(t)

	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/frame" {
			fmt.Fprint(w, `<!doctype html><input id="inner" value="Lovelace">`)
			return
		}

		fmt.Fprint(w, `<!doctype html><input id="name" value="Ada"><iframe src="/frame"></iframe>`)
	}))
	defer site.Close()

	ctx, tab := chromeTab(t)
	if err := tab.Open(ctx, site.URL); err != nil {
		t.Fatal(err)
	}

	for loaded := false; !loaded; time.Sleep(50 * time.Millisecond) {
		if err := tab.Eval(ctx, "!!document.querySelector('iframe')?.contentDocument?.getElementById('inner')", &loaded); err != nil {
			t.Fatal(err)
		}
	}

	ask := func(query func(string) (json.RawMessage, error), body string) string {
		t.Helper()

		out, err := query(body)
		if err != nil {
			t.Fatal(err)
		}

		return string(out)
	}
	top := func(body string) (json.RawMessage, error) { return Query(ctx, tab, body) }

	var refs []string
	if err := json.Unmarshal([]byte(ask(top, "return [ref(document.getElementById('name')), ref(document.querySelector('iframe'))]")), &refs); err != nil {
		t.Fatal(err)
	}

	if got := ask(top, "return el("+cdp.QuoteJS(refs[0])+").value"); got != `"Ada"` {
		t.Errorf("el(%s).value = %s", refs[0], got)
	}

	if got := ask(top, "return [el('e999'), el("+cdp.QuoteJS(refs[1]+".e1")+")]"); got != "[null,null]" {
		t.Errorf("a ref that is not there, and one in a frame: %s", got)
	}

	inner := func(body string) (json.RawMessage, error) { return QueryIn(ctx, tab, refs[1], body) }

	var innerRef string
	if err := json.Unmarshal([]byte(ask(inner, "return ref(document.getElementById('inner'))")), &innerRef); err != nil {
		t.Fatal(err)
	}

	if got := ask(inner, "return el("+cdp.QuoteJS(innerRef)+").value"); !strings.HasPrefix(innerRef, refs[1]+".") || got != `"Lovelace"` {
		t.Errorf("in the frame, el(%s).value = %s", innerRef, got)
	}

	target, local, err := Resolve(ctx, tab, innerRef)
	if err != nil {
		t.Fatal(err)
	}

	if got := ask(func(body string) (json.RawMessage, error) { return Query(ctx, target, body) }, "return el("+cdp.QuoteJS(local)+").value"); got != `"Lovelace"` {
		t.Errorf("Resolve then Query: el(%s).value = %s", local, got)
	}
}

// WaitFor re-runs its body, with el(ref), each time the page changes, until it is truthy; one that throws
// (an element that is gone) is not yet, and stays so until ctx ends. Run with BF_CDP_TEST=1.
func TestWaitForElInChrome(t *testing.T) {
	t.Parallel()
	browsertest.Require(t)

	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `<!doctype html><input id="name" value="Ada">
<button id="go" onclick="setTimeout(() => { const input = document.getElementById('name'); input.value = 'Lovelace'; input.dataset.done = '1'; }, 300)">Go</button>`)
	}))
	defer site.Close()

	ctx, tab := chromeTab(t)
	if err := tab.Open(ctx, site.URL); err != nil {
		t.Fatal(err)
	}

	if _, err := tab.WaitFor(ctx, "document.getElementById('go')"); err != nil {
		t.Fatal(err)
	}

	var ref string
	if err := tab.Eval(ctx, scoped("", "return ref(document.getElementById('name'))"), &ref); err != nil {
		t.Fatal(err)
	}

	if _, err := Query(ctx, tab, "document.getElementById('go').click()"); err != nil {
		t.Fatal(err)
	}

	waitCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	start := time.Now()

	if ok, err := WaitFor(waitCtx, tab, "return el("+cdp.QuoteJS(ref)+").value === 'Lovelace'"); !ok || err != nil {
		t.Fatalf("WaitFor el(%s).value: %v %v", ref, ok, err)
	}

	if waited := time.Since(start); waited < 200*time.Millisecond {
		t.Errorf("WaitFor returned after %v, before the page changed", waited)
	}

	goneCtx, cancelGone := context.WithTimeout(ctx, 500*time.Millisecond)
	defer cancelGone()

	if ok, err := WaitFor(goneCtx, tab, "return el('e999').value"); ok || err != nil {
		t.Errorf("WaitFor on a ref that is not there: %v %v, want false and no error", ok, err)
	}
}

// WaitFor offers deep(css), which reaches a closed shadow root: a field a web component draws there after
// the wait starts is seen when it appears. Run with BF_CDP_TEST=1.
func TestWaitForDeepInChrome(t *testing.T) {
	t.Parallel()
	browsertest.Require(t)

	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `<!doctype html><sign-up id="host" style="display: block; height: 80px"></sign-up>
<script>const root = host.attachShadow({mode: "closed"}); setTimeout(() => { root.innerHTML = '<input name="email">'; }, 300);</script>`)
	}))
	defer site.Close()

	ctx, tab := chromeTab(t)
	if err := tab.Open(ctx, site.URL); err != nil {
		t.Fatal(err)
	}

	waitCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	if ok, err := WaitFor(waitCtx, tab, "return deep('input[name=email]').length > 0"); !ok || err != nil {
		t.Fatalf("WaitFor deep in a closed shadow root: %v %v", ok, err)
	}
}
