package page

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/singh-pk/browserfriend/browser/browsertest"
	"github.com/singh-pk/browserfriend/cdp"
)

// fakeTab is a scripted Tab. Eval works out which helper a script calls (pageTools.<function> from js())
// and answers from a handler; input calls are logged.
type fakeTab struct {
	handlers map[string]func(args []any) any // per-helper answers
	evalErr  map[string]error                // helper -> error from Eval
	inputErr map[string]error                // "click", "wheel", "move" -> error
	log      []string
}

var inView = []float64{100, 300, 200, 30, 1200, 800}

func newFake() *fakeTab {
	return &fakeTab{handlers: map[string]func([]any) any{}, evalErr: map[string]error{}, inputErr: map[string]error{}}
}

// call splits a script into the helper it calls and its arguments.
func call(expr string) (string, []any) {
	const prefix = "return pageTools."

	i := strings.LastIndex(expr, prefix)
	if i < 0 {
		panic("unknown script: " + expr[:min(80, len(expr))])
	}

	name, argsJSON, _ := strings.Cut(expr[i+len(prefix):], "(")
	argsJSON = strings.TrimSuffix(argsJSON, "); })()")

	var args []any
	if err := json.Unmarshal([]byte("["+argsJSON+"]"), &args); err != nil {
		panic(fmt.Sprintf("bad args in %q: %v", expr[i:], err))
	}

	return name, args
}

func (f *fakeTab) Eval(ctx context.Context, expr string, out any) error {
	name, args := call(expr)

	f.log = append(f.log, "eval:"+name)
	if err := f.evalErr[name]; err != nil {
		return err
	}

	var answer any

	switch handler := f.handlers[name]; {
	case handler != nil:
		answer = handler(args)
	case name == "refRect":
		answer = inView
	case name == "hit":
		answer = true
	}

	data, err := json.Marshal(answer)
	if err != nil {
		return err
	}

	return json.Unmarshal(data, out)
}

func (f *fakeTab) input(kind, detail string) error {
	f.log = append(f.log, kind+detail)
	return f.inputErr[kind]
}

func (f *fakeTab) Click(ctx context.Context, x, y float64) error {
	return f.input("click", fmt.Sprintf(":%g,%g", x, y))
}

func (f *fakeTab) Type(ctx context.Context, text string) error {
	return f.input("type", ":"+text)
}

func (f *fakeTab) MoveTo(ctx context.Context, x, y float64) error {
	return f.input("move", fmt.Sprintf(":%g,%g", x, y))
}

func (f *fakeTab) Drag(ctx context.Context, fromX, fromY, toX, toY float64) error {
	return f.input("drag", fmt.Sprintf(":%g,%g>%g,%g", fromX, fromY, toX, toY))
}

func (f *fakeTab) Wheel(ctx context.Context, dy float64) error {
	return f.input("wheel", fmt.Sprintf(":%g", dy))
}

func (f *fakeTab) ScrollEnd(ctx context.Context) error {
	f.log = append(f.log, "scrollend")
	return ctx.Err()
}

// inputs is the log without the evals: what a person watching would see.
func (f *fakeTab) inputs() []string {
	var out []string

	for _, entry := range f.log {
		if !strings.HasPrefix(entry, "eval:") && !strings.HasPrefix(entry, "move:") && entry != "scrollend" {
			out = append(out, entry)
		}
	}

	return out
}

func (f *fakeTab) did(entry string) bool {
	for _, logged := range f.log {
		if logged == entry || strings.HasPrefix(logged, entry+":") {
			return true
		}
	}

	return false
}

// box makes a refRect handler that answers each box in turn, then the last one for good.
func box(ys ...float64) func([]any) any {
	return func([]any) any {
		y := ys[0]
		if len(ys) > 1 {
			ys = ys[1:]
		}

		return []float64{100, y, 200, 30, 1200, 800}
	}
}

func TestClickRef(t *testing.T) {
	t.Parallel()

	ctx := context.Background()

	t.Run("scrolls a far element into view and clicks inside it", func(t *testing.T) {
		fake := newFake()
		fake.handlers["refRect"] = box(2000, 1300, 600)

		if err := ClickRef(ctx, fake, "e1"); err != nil {
			t.Fatal(err)
		}

		inputs := fake.inputs()
		// Each wheel turn is capped at 700px; at 600 the box is in view.
		if len(inputs) != 3 || inputs[0] != "wheel:700" || inputs[1] != "wheel:700" || !strings.HasPrefix(inputs[2], "click:") {
			t.Fatalf("inputs %v", inputs)
		}

		var x, y float64
		fmt.Sscanf(inputs[2], "click:%g,%g", &x, &y)

		if x < 100 || x > 300 || y < 600 || y > 630 {
			t.Errorf("click (%v, %v) outside the box", x, y)
		}

		if !fake.did("move") {
			t.Error("pointer never moved into the window")
		}
	})
	t.Run("no such element", func(t *testing.T) {
		fake := newFake()

		fake.handlers["refRect"] = func([]any) any { return nil }
		if err := ClickRef(ctx, fake, "e3"); err == nil || err.Error() != "e3 is not on the page now: take a new snapshot" || len(fake.inputs()) != 0 {
			t.Errorf("%v %v", err, fake.inputs())
		}
	})
	t.Run("the element goes away", func(t *testing.T) {
		fake := newFake()
		calls := 0
		fake.handlers["refRect"] = func([]any) any {
			if calls++; calls > 1 {
				return nil
			}

			return inView
		}

		fake.handlers["hit"] = func([]any) any { return false } // so it measures again

		if err := ClickRef(ctx, fake, "e1"); err == nil || err.Error() != "e1 is not on the page now: take a new snapshot" || fake.did("click") {
			t.Errorf("%v %v", err, fake.inputs())
		}
	})
	t.Run("moves away from an overlay", func(t *testing.T) {
		fake := newFake()
		hits := 0

		fake.handlers["hit"] = func([]any) any { hits++; return hits > 1 }
		if err := ClickRef(ctx, fake, "e1"); err != nil {
			t.Fatal(err)
		}

		// centerY=315 is in the top half, so it is moved towards 70% of the window: 315-560.
		if inputs := fake.inputs(); len(inputs) != 2 || !strings.HasPrefix(inputs[0], "wheel:-24") || !strings.HasPrefix(inputs[1], "click:") {
			t.Errorf("inputs %v", inputs)
		}
	})
	t.Run("gives up on an overlay after three tries", func(t *testing.T) {
		fake := newFake()

		fake.handlers["hit"] = func([]any) any { return false }
		if err := ClickRef(ctx, fake, "e1"); err != nil {
			t.Fatal(err)
		}

		if count := len(fake.inputs()); count != 4 {
			t.Errorf("%d inputs, want 3 wheel turns and the click: %v", count, fake.inputs())
		}
	})
	t.Run("never comes into view", func(t *testing.T) {
		fake := newFake()

		fake.handlers["refRect"] = box(5000)
		if err := ClickRef(ctx, fake, "e1"); err == nil || err.Error() != "could not scroll it into view" {
			t.Errorf("err = %v", err)
		}
	})
	t.Run("holds the mouse over the frame the element is in", func(t *testing.T) {
		fake := newFake()
		turns := 0

		fake.handlers["refRect"] = func([]any) any {
			turns++
			if turns > 2 {
				return []float64{100, 300, 80, 30, 1200, 800, 250, 400}
			}

			return []float64{100, 2000, 80, 30, 1200, 800, 250, 400}
		}
		if err := ClickRef(ctx, fake, "e1"); err != nil {
			t.Fatal(err)
		}

		var moves []string

		for _, entry := range fake.log {
			if strings.HasPrefix(entry, "move:") {
				moves = append(moves, entry)
			}
		}

		if len(moves) != 2 || moves[0] != "move:250,400" || moves[1] != "move:250,400" {
			t.Errorf("moves %v, want one over the frame before each wheel turn", moves)
		}
	})
	t.Run("wide boxes are hit near the left", func(t *testing.T) {
		fake := newFake()

		fake.handlers["refRect"] = func([]any) any { return []float64{0, 300, 1000, 100, 1200, 800} }
		if err := ClickRef(ctx, fake, "e1"); err != nil {
			t.Fatal(err)
		}

		var x, y float64
		fmt.Sscanf(fake.inputs()[0], "click:%g,%g", &x, &y)

		if x < 40 || x > 200 {
			t.Errorf("x = %v", x)
		}
	})
	t.Run("errors pass through", func(t *testing.T) {
		boom := errors.New("boom")

		for _, testCase := range []struct {
			name string
			set  func(*fakeTab)
		}{
			{"eval", func(f *fakeTab) { f.evalErr["refRect"] = boom }},
			{"wheel", func(f *fakeTab) { f.handlers["refRect"] = box(2000); f.inputErr["wheel"] = boom }},
			{"move", func(f *fakeTab) { f.handlers["refRect"] = box(2000); f.inputErr["move"] = boom }},
			{"click", func(f *fakeTab) { f.inputErr["click"] = boom }},
		} {
			fake := newFake()
			testCase.set(fake)

			if err := ClickRef(ctx, fake, "e1"); !errors.Is(err, boom) {
				t.Errorf("%s: %v", testCase.name, err)
			}
		}

		cancelledCtx, cancel := context.WithCancel(ctx)
		cancel()

		fake := newFake()

		fake.handlers["refRect"] = box(2000)
		if err := ClickRef(cancelledCtx, fake, "e1"); !errors.Is(err, context.Canceled) {
			t.Errorf("a cancelled scroll: %v", err)
		}
	})
}

// ClickRef in a real Chrome: a link below the fold is wheeled into view and clicked, and a ref whose
// element is gone is not. Run with BF_CDP_TEST=1.
func TestClickRefInChrome(t *testing.T) {
	t.Parallel()
	browsertest.Require(t)

	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `<div style="height:2500px"></div>
<a id="r" href="#" onclick="document.title='clicked:'+this.textContent;return false">second</a>`)
	}))
	defer site.Close()

	ctx, tab := chromeTab(t)
	if err := tab.Open(ctx, site.URL); err != nil {
		t.Fatal(err)
	}

	var ref string
	if err := tab.Eval(ctx, "(() => { "+lib+"return pageTools.ref(document.getElementById('r')); })()", &ref); err != nil {
		t.Fatal(err)
	}

	if err := ClickRef(ctx, tab, ref); err != nil {
		t.Fatalf("ClickRef: %v", err)
	}

	var title string
	if err := tab.Eval(ctx, "document.title", &title); err != nil || title != "clicked:second" {
		t.Fatalf("title = %q, %v (the link below the fold was not clicked)", title, err)
	}

	if err := tab.Eval(ctx, "document.getElementById('r').remove()", nil); err != nil {
		t.Fatal(err)
	}

	if err := ClickRef(ctx, tab, ref); err == nil || !strings.Contains(err.Error(), "is not on the page now") {
		t.Fatalf("ClickRef on a removed element: %v", err)
	}
}

// ClickRef in a real Chrome on checkboxes and radios a form hides behind a styled label: hidden, see
// through, or a pixel big, with the label wrapping them or naming them with for. Each is ticked, the hidden
// ones by a click on their label's own words and not on the link in it. Run with BF_CDP_TEST=1.
func TestClickRefHiddenInputInChrome(t *testing.T) {
	t.Parallel()
	browsertest.Require(t)

	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `<style>label{display:inline-block;padding:10px;border:1px solid} .tiny{position:absolute;width:1px;height:1px;overflow:hidden;clip:rect(0 0 0 0)}</style>
<p><input type=checkbox id=none style="display:none"><label for=none><a href="#terms" onclick="document.title='terms';return false">Terms</a> I agree</label></p>
<p><input type=radio id=unseen style="visibility:hidden"><label for=unseen>Remote</label></p>
<p><label><input type=checkbox id=clear style="opacity:0;width:20px;height:20px">See-through</label></p>
<p><input type=checkbox id=tiny class=tiny><label for=tiny>Tiny</label></p>
<div style="height:2000px"></div>
<p><label><input type=checkbox id=far style="display:none">Below the fold</label></p>`)
	}))
	defer site.Close()

	ctx, tab := chromeTab(t)
	if err := tab.Open(ctx, site.URL); err != nil {
		t.Fatal(err)
	}

	for _, id := range []string{"none", "unseen", "clear", "tiny", "far"} {
		var ref string
		if err := tab.Eval(ctx, "(() => { "+lib+"return pageTools.ref(document.getElementById('"+id+"')); })()", &ref); err != nil {
			t.Fatal(err)
		}

		if err := ClickRef(ctx, tab, ref); err != nil {
			t.Fatalf("ClickRef on %s: %v", id, err)
		}

		var checked bool
		if err := tab.Eval(ctx, "document.getElementById('"+id+"').checked", &checked); err != nil || !checked {
			t.Errorf("%s checked %v, %v", id, checked, err)
		}
	}

	var title string
	if err := tab.Eval(ctx, "document.title", &title); err != nil || title == "terms" {
		t.Errorf("title %q, %v: the click opened the link in the label", title, err)
	}
}

// ClickRef in a real Chrome on controls inside a shadow root: a click focuses the field, the keys
// reach it, and a click on the button inside the same root sends. Run with BF_CDP_TEST=1.
func TestClickRefInShadowRootInChrome(t *testing.T) {
	t.Parallel()
	browsertest.Require(t)

	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `<!doctype html><div tabindex="0" aria-label="Panel"><div id="host"></div></div>
<script>const root = host.attachShadow({mode: "open"});
root.innerHTML = '<input id="message" placeholder="Message"> <button id="send">Send</button>';
root.getElementById("send").onclick = () => { document.title = "sent:" + root.getElementById("message").value; };</script>`)
	}))
	defer site.Close()

	ctx, tab := chromeTab(t)
	if err := tab.Open(ctx, site.URL); err != nil {
		t.Fatal(err)
	}

	var refs []string
	if err := tab.Eval(ctx, "(() => { "+lib+"const root = document.getElementById('host').shadowRoot; return [pageTools.ref(root.getElementById('message')), pageTools.ref(root.getElementById('send'))]; })()", &refs); err != nil || len(refs) != 2 {
		t.Fatalf("refs %v: %v", refs, err)
	}

	if err := ClickRef(ctx, tab, refs[0]); err != nil {
		t.Fatalf("ClickRef on the field: %v", err)
	}

	if err := tab.Type(ctx, "hello"); err != nil {
		t.Fatal(err)
	}

	if err := ClickRef(ctx, tab, refs[1]); err != nil {
		t.Fatalf("ClickRef on the button: %v", err)
	}

	var title string
	if err := tab.Eval(ctx, "document.title", &title); err != nil || title != "sent:hello" {
		t.Fatalf("title = %q, %v (the keys or the click did not reach the shadow root)", title, err)
	}
}

// hit in a real Chrome on a component (a custom element whose shadow root draws all of it): a point on it lands on what the root draws, and that counts as the component, not as
// something covering it. A banner over it still covers it. Run with BF_CDP_TEST=1.
func TestHitOnShadowComponentInChrome(t *testing.T) {
	t.Parallel()
	browsertest.Require(t)

	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `<!doctype html><x-button id="open"></x-button><x-button id="under"></x-button>
<div style="position:fixed;left:0;right:0;top:300px;height:100px;background:#fff">banner</div>
<script>for (const id of ["open", "under"]) { const host = document.getElementById(id); host.style = "display:block;width:200px;height:60px;margin:" + (id === "under" ? "220px" : "20px") + " 0";
  host.attachShadow({mode: "open"}).innerHTML = '<button style="width:100%;height:100%">Go</button>'; }</script>`)
	}))
	defer site.Close()

	ctx, tab := chromeTab(t)
	if err := tab.Open(ctx, site.URL); err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct {
		id   string
		want bool
	}{{"open", true}, {"under", false}} {
		var hit bool

		script := "(() => { " + lib + "const host = document.getElementById(" + cdp.QuoteJS(tc.id) + "); const box = pageTools.target(host); return pageTools.hit(box[0] + box[2] / 2, box[1] + box[3] / 2); })()"
		if err := tab.Eval(ctx, script, &hit); err != nil || hit != tc.want {
			t.Errorf("hit on %s = %v, %v; want %v", tc.id, hit, err, tc.want)
		}
	}
}

// ClickCSS and ClickWhere in a real Chrome: the nth visible match is clicked (a hidden one is not
// counted), so is the match a function picks, and no match reports false. Run with BF_CDP_TEST=1.
func TestClickCSSInChrome(t *testing.T) {
	t.Parallel()
	browsertest.Require(t)

	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `<div style="height:2500px"></div>
<button style="display:none" onclick="document.title=this.textContent">hidden</button>
<button onclick="document.title=this.textContent">first</button>
<button onclick="document.title=this.textContent">second</button>
<button onclick="document.title=this.textContent" data-who="ada">third</button>`)
	}))
	defer site.Close()

	ctx, tab := chromeTab(t)
	if err := tab.Open(ctx, site.URL); err != nil {
		t.Fatal(err)
	}

	title := func() string {
		var title string
		if err := tab.Eval(ctx, "document.title", &title); err != nil {
			t.Fatal(err)
		}

		return title
	}

	if found, err := ClickCSS(ctx, tab, "button", 1); err != nil || !found || title() != "second" {
		t.Fatalf("ClickCSS(button, 1) = %v, %v; title %q", found, err, title())
	}

	if found, err := ClickWhere(ctx, tab, "button", `element => element.dataset.who === `+cdp.QuoteJS("ada")); err != nil || !found || title() != "third" {
		t.Fatalf("ClickWhere = %v, %v; title %q", found, err, title())
	}

	if found, err := ClickCSS(ctx, tab, "button", 3); err != nil || found {
		t.Fatalf("ClickCSS past the visible matches = %v, %v", found, err)
	}

	if found, err := ClickWhere(ctx, tab, "button", "element => false"); err != nil || found {
		t.Fatalf("ClickWhere with no match = %v, %v", found, err)
	}
}

// DragRef in a real Chrome: a slider is carried from its handle, and a box is dropped on another
// element, through the page's own mouse handlers. Run with BF_CDP_TEST=1.
func TestDragRefInChrome(t *testing.T) {
	t.Parallel()
	browsertest.Require(t)

	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `<!doctype html><input id="slider" type="range" min="0" max="100" value="20" style="width:300px">
<div id="box" style="position:absolute;left:40px;top:120px;width:60px;height:60px;background:#ccc"></div>
<div id="bin" style="position:absolute;left:400px;top:300px;width:120px;height:80px;background:#eee"></div>
<script>
let held = false;
box.onmousedown = () => { held = true; };
addEventListener('mouseup', event => { if (held && document.elementsFromPoint(event.clientX, event.clientY).includes(bin)) document.title = 'dropped'; held = false; });
</script>`)
	}))
	defer site.Close()

	ctx, tab := chromeTab(t)
	if err := tab.Open(ctx, site.URL); err != nil {
		t.Fatal(err)
	}

	refs := map[string]string{}

	for _, id := range []string{"slider", "box", "bin"} {
		var ref string
		if err := tab.Eval(ctx, "(() => { "+lib+"return pageTools.ref(document.getElementById("+cdp.QuoteJS(id)+")); })()", &ref); err != nil {
			t.Fatal(id, err)
		}

		refs[id] = ref
	}

	if err := DragRef(ctx, tab, refs["slider"], "", 120, 0); err != nil {
		t.Fatal(err)
	}

	// 120 px of the 284 px track from 20: about 62.
	var value float64
	if err := tab.Eval(ctx, "+document.getElementById('slider').value", &value); err != nil || value < 50 || value > 75 {
		t.Errorf("slider value %v after dragging its handle right, %v", value, err)
	}

	if err := DragRef(ctx, tab, refs["box"], refs["bin"], 0, 0); err != nil {
		t.Fatal(err)
	}

	var title string
	if err := tab.Eval(ctx, "document.title", &title); err != nil || title != "dropped" {
		t.Errorf("title %q, %v: the box was not dropped on the bin", title, err)
	}
}

func TestJSBuildsCall(t *testing.T) {
	t.Parallel()

	script := js("refRect", "e2")
	if !strings.HasPrefix(script, "(() => { const pageTools = window.__bfPage") || !strings.HasSuffix(script, `return pageTools.refRect("e2"); })()`) {
		t.Errorf("unexpected script shape: ...%s", script[len(script)-80:])
	}

	if got := js("hit", 12.5, 300.0); !strings.HasSuffix(got, `return pageTools.hit(12.5, 300); })()`) {
		t.Errorf("float args: ...%s", got[len(got)-40:])
	}

	// Values from the caller are data: quotes, backslashes and line separators are escaped, never
	// spliced into the code.
	hostile := "a\"); alert(1); (\"\\</script>\u2028"
	got := js("refRect", hostile)

	want, _ := json.Marshal(hostile)
	if !strings.HasSuffix(got, `return pageTools.refRect(`+string(want)+`); })()`) {
		t.Errorf("hostile arg not JSON-encoded: ...%s", got[len(got)-80:])
	}
}
