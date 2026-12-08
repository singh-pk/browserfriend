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
)

// fakeTab is a scripted Tab. Eval works out which helper a script calls (pageTools.<function> from js())
// and answers from a handler; input calls are logged.
type fakeTab struct {
	handlers           map[string]func(args []any) any // per-helper answers
	evalErr            map[string]error                // helper -> error from Eval
	inputErr           map[string]error                // "click", "wheel", "move" -> error
	log                []string
	pointerX, pointerY float64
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

func (f *fakeTab) MoveTo(ctx context.Context, x, y float64) error {
	f.pointerX, f.pointerY = x, y
	return f.input("move", "")
}

func (f *fakeTab) Wheel(ctx context.Context, dy float64) error {
	return f.input("wheel", fmt.Sprintf(":%g", dy))
}

func (f *fakeTab) Pointer() (float64, float64) { return f.pointerX, f.pointerY }

func (f *fakeTab) ScrollEnd(ctx context.Context) error {
	f.log = append(f.log, "scrollend")
	return ctx.Err()
}

// inputs is the log without the evals: what a person watching would see.
func (f *fakeTab) inputs() []string {
	var out []string

	for _, entry := range f.log {
		if !strings.HasPrefix(entry, "eval:") && entry != "move" && entry != "scrollend" {
			out = append(out, entry)
		}
	}

	return out
}

func (f *fakeTab) did(entry string) bool {
	for _, logged := range f.log {
		if logged == entry {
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
		fake.handlers["refRect"] = box(2000, 2000, 1300, 600)

		ok, err := Driver{Tab: fake}.ClickRef(ctx, "e1")
		if err != nil || !ok {
			t.Fatal(ok, err)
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
		if ok, err := (Driver{Tab: fake}).ClickRef(ctx, "e3"); ok || err != nil || len(fake.inputs()) != 0 {
			t.Errorf("%v %v %v", ok, err, fake.inputs())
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

		if ok, err := (Driver{Tab: fake}).ClickRef(ctx, "e1"); ok || err == nil || err.Error() != "the element went away" {
			t.Errorf("%v %v", ok, err)
		}
	})
	t.Run("moves away from an overlay", func(t *testing.T) {
		fake := newFake()
		hits := 0

		fake.handlers["hit"] = func([]any) any { hits++; return hits > 1 }
		if _, err := (Driver{Tab: fake}).ClickRef(ctx, "e1"); err != nil {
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
		if _, err := (Driver{Tab: fake}).ClickRef(ctx, "e1"); err != nil {
			t.Fatal(err)
		}

		if count := len(fake.inputs()); count != 4 {
			t.Errorf("%d inputs, want 3 wheel turns and the click: %v", count, fake.inputs())
		}
	})
	t.Run("never comes into view", func(t *testing.T) {
		fake := newFake()

		fake.handlers["refRect"] = box(5000)
		if _, err := (Driver{Tab: fake}).ClickRef(ctx, "e1"); err == nil || err.Error() != "could not scroll it into view" {
			t.Errorf("err = %v", err)
		}
	})
	t.Run("wide boxes are hit near the left", func(t *testing.T) {
		fake := newFake()

		fake.handlers["refRect"] = func([]any) any { return []float64{0, 300, 1000, 100, 1200, 800} }
		if _, err := (Driver{Tab: fake}).ClickRef(ctx, "e1"); err != nil {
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

			if _, err := (Driver{Tab: fake}).ClickRef(ctx, "e1"); !errors.Is(err, boom) {
				t.Errorf("%s: %v", testCase.name, err)
			}
		}

		cancelledCtx, cancel := context.WithCancel(ctx)
		cancel()

		fake := newFake()

		fake.handlers["refRect"] = box(2000)
		if _, err := (Driver{Tab: fake}).ClickRef(cancelledCtx, "e1"); !errors.Is(err, context.Canceled) {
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
	if err := tab.Navigate(ctx, site.URL); err != nil {
		t.Fatal(err)
	}

	var ref string
	if err := tab.Eval(ctx, "(() => { "+lib+"return pageTools.ref(document.getElementById('r')); })()", &ref); err != nil {
		t.Fatal(err)
	}

	driver := Driver{Tab: tab}
	if ok, err := driver.ClickRef(ctx, ref); err != nil || !ok {
		t.Fatalf("ClickRef = %v, %v", ok, err)
	}

	var title string
	if err := tab.Eval(ctx, "document.title", &title); err != nil || title != "clicked:second" {
		t.Fatalf("title = %q, %v (the link below the fold was not clicked)", title, err)
	}

	if err := tab.Eval(ctx, "document.getElementById('r').remove()", nil); err != nil {
		t.Fatal(err)
	}

	if ok, err := driver.ClickRef(ctx, ref); err != nil || ok {
		t.Fatalf("ClickRef on a removed element = %v, %v", ok, err)
	}
}

func TestFraction(t *testing.T) {
	t.Parallel()

	keys := []string{"", "first_name", "email", "Submit", "e12", "q1opt"}
	for _, key := range keys {
		for salt := 0; salt < 4; salt++ {
			value := fraction(key, salt)
			if value < 0 || value >= 1 {
				t.Errorf("fraction(%q, %d) = %v, out of [0,1)", key, salt, value)
			}

			if value != fraction(key, salt) {
				t.Errorf("fraction(%q, %d) not stable", key, salt)
			}
		}
	}

	// The click point varies with the key and with the axis (salt), so not every element is hit dead centre.
	if fraction("first_name", 1) == fraction("first_name", 2) && fraction("email", 1) == fraction("email", 2) {
		t.Error("salt does not change the fraction")
	}

	seen := map[float64]bool{}
	for _, key := range keys {
		seen[fraction(key, 1)] = true
	}

	if len(seen) < 3 {
		t.Errorf("fraction barely varies across keys: %v", seen)
	}

	if x, y := land(500, 300, 100, 40, "e4"); x < 500 || x > 600 || y < 300 || y > 340 {
		t.Errorf("land (%v, %v) outside the box", x, y)
	}

	x1, y1 := land(500, 300, 100, 40, "e4")
	if x2, y2 := land(500, 300, 100, 40, "e4"); x1 != x2 || y1 != y2 {
		t.Error("land not stable")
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
