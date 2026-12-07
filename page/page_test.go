package page

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
)

// fakeTab is a scripted Tab. Eval works out which helper a script calls (PG.<fn> from js()) and
// answers from a handler; input calls are logged.
type fakeTab struct {
	h       map[string]func(args []any) any // per-helper answers
	evalErr map[string]error                // helper -> error from Eval
	inErr   map[string]error                // "click", "wheel", "move" -> error
	log     []string
	px, py  float64
}

var inView = []float64{100, 300, 200, 30, 1200, 800}

func newFake() *fakeTab {
	return &fakeTab{h: map[string]func([]any) any{}, evalErr: map[string]error{}, inErr: map[string]error{}}
}

// call splits a script into the helper it calls and its arguments.
func call(expr string) (string, []any) {
	const p = "return PG."
	i := strings.LastIndex(expr, p)
	if i < 0 {
		panic("unknown script: " + expr[:min(80, len(expr))])
	}
	name, argStr, _ := strings.Cut(expr[i+len(p):], "(")
	argStr = strings.TrimSuffix(argStr, "); })()")
	// ClickWhere passes the caller's function as the variable match, defined before the call.
	match := strings.HasSuffix(argStr, ", match")
	argStr = strings.TrimSuffix(argStr, ", match")
	var args []any
	if err := json.Unmarshal([]byte("["+argStr+"]"), &args); err != nil {
		panic(fmt.Sprintf("bad args in %q: %v", expr[i:], err))
	}
	if match {
		m := expr[strings.Index(expr, "const match = (")+len("const match = ("):]
		args = append(args, "match:"+m[:strings.Index(m, "\n); return PG.")])
	}
	return name, args
}

func (f *fakeTab) Eval(ctx context.Context, expr string, out any) error {
	name, args := call(expr)
	f.log = append(f.log, "eval:"+name)
	if err := f.evalErr[name]; err != nil {
		return err
	}
	var v any
	switch h := f.h[name]; {
	case h != nil:
		v = h(args)
	case name == "cssRect":
		v = inView
	case name == "hit":
		v = true
	}
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, out)
}

func (f *fakeTab) input(kind, detail string) error {
	f.log = append(f.log, kind+detail)
	return f.inErr[kind]
}

func (f *fakeTab) Click(ctx context.Context, x, y float64) error {
	return f.input("click", fmt.Sprintf(":%g,%g", x, y))
}

func (f *fakeTab) MoveTo(ctx context.Context, x, y float64) error {
	f.px, f.py = x, y
	return f.input("move", "")
}

func (f *fakeTab) Wheel(ctx context.Context, dy float64) error {
	return f.input("wheel", fmt.Sprintf(":%g", dy))
}

func (f *fakeTab) Pointer() (float64, float64) { return f.px, f.py }

func (f *fakeTab) ScrollEnd(ctx context.Context) error {
	f.log = append(f.log, "scrollend")
	return ctx.Err()
}

// inputs is the log without the evals: what a person watching would see.
func (f *fakeTab) inputs() []string {
	var out []string
	for _, l := range f.log {
		if !strings.HasPrefix(l, "eval:") && l != "move" && l != "scrollend" {
			out = append(out, l)
		}
	}
	return out
}

func (f *fakeTab) did(entry string) bool {
	for _, l := range f.log {
		if l == entry {
			return true
		}
	}
	return false
}

// box makes a cssRect handler that answers each box in turn, then the last one for good.
func box(ys ...float64) func([]any) any {
	return func([]any) any {
		y := ys[0]
		if len(ys) > 1 {
			ys = ys[1:]
		}
		return []float64{100, y, 200, 30, 1200, 800}
	}
}

func TestClickCSS(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	t.Run("scrolls a far element into view and clicks inside it", func(t *testing.T) {
		ft := newFake()
		ft.h["cssRect"] = box(2000, 2000, 1300, 600)
		ok, err := Driver{T: ft}.ClickCSS(ctx, "a.r", 0)
		if err != nil || !ok {
			t.Fatal(ok, err)
		}
		in := ft.inputs()
		// Each wheel turn is capped at 700px; at 600 the box is in view.
		if len(in) != 3 || in[0] != "wheel:700" || in[1] != "wheel:700" || !strings.HasPrefix(in[2], "click:") {
			t.Fatalf("inputs %v", in)
		}
		var x, y float64
		fmt.Sscanf(in[2], "click:%g,%g", &x, &y)
		if x < 100 || x > 300 || y < 600 || y > 630 {
			t.Errorf("click (%v, %v) outside the box", x, y)
		}
		if !ft.did("move") {
			t.Error("pointer never moved into the window")
		}
	})
	t.Run("no such element", func(t *testing.T) {
		ft := newFake()
		ft.h["cssRect"] = func([]any) any { return nil }
		if ok, err := (Driver{T: ft}).ClickCSS(ctx, "a.r", 3); ok || err != nil || len(ft.inputs()) != 0 {
			t.Errorf("%v %v %v", ok, err, ft.inputs())
		}
	})
	t.Run("the element goes away", func(t *testing.T) {
		ft := newFake()
		n := 0
		ft.h["cssRect"] = func([]any) any {
			if n++; n > 1 {
				return nil
			}
			return inView
		}
		if ok, err := (Driver{T: ft}).ClickCSS(ctx, "a.r", 0); ok || err == nil || err.Error() != "the element went away" {
			t.Errorf("%v %v", ok, err)
		}
	})
	t.Run("moves away from an overlay", func(t *testing.T) {
		ft := newFake()
		hits := 0
		ft.h["hit"] = func([]any) any { hits++; return hits > 1 }
		if _, err := (Driver{T: ft}).ClickCSS(ctx, "a.r", 0); err != nil {
			t.Fatal(err)
		}
		// cy=315 is in the top half, so it is moved towards 70% of the window: 315-560.
		if in := ft.inputs(); len(in) != 2 || !strings.HasPrefix(in[0], "wheel:-24") || !strings.HasPrefix(in[1], "click:") {
			t.Errorf("inputs %v", in)
		}
	})
	t.Run("gives up on an overlay after three tries", func(t *testing.T) {
		ft := newFake()
		ft.h["hit"] = func([]any) any { return false }
		if _, err := (Driver{T: ft}).ClickCSS(ctx, "a.r", 0); err != nil {
			t.Fatal(err)
		}
		if n := len(ft.inputs()); n != 4 {
			t.Errorf("%d inputs, want 3 wheel turns and the click: %v", n, ft.inputs())
		}
	})
	t.Run("never comes into view", func(t *testing.T) {
		ft := newFake()
		ft.h["cssRect"] = box(5000)
		if _, err := (Driver{T: ft}).ClickCSS(ctx, "a.r", 0); err == nil || err.Error() != "could not scroll it into view" {
			t.Errorf("err = %v", err)
		}
	})
	t.Run("wide boxes are hit near the left", func(t *testing.T) {
		ft := newFake()
		ft.h["cssRect"] = func([]any) any { return []float64{0, 300, 1000, 100, 1200, 800} }
		if _, err := (Driver{T: ft}).ClickCSS(ctx, "a.r", 0); err != nil {
			t.Fatal(err)
		}
		var x, y float64
		fmt.Sscanf(ft.inputs()[0], "click:%g,%g", &x, &y)
		if x < 40 || x > 200 {
			t.Errorf("x = %v", x)
		}
	})
	t.Run("an element in a frame is wheeled over the frame", func(t *testing.T) {
		ft := newFake()
		n := 0
		ft.h["cssRect"] = func([]any) any {
			if n++; n <= 3 {
				return []float64{100, 200, 400, 300, 1200, 800, 450} // the frame, 450px to scroll inside it
			}
			return inView
		}
		if _, err := (Driver{T: ft}).ClickCSS(ctx, "a.r", 0); err != nil {
			t.Fatal(err)
		}
		if in := ft.inputs(); len(in) != 3 || in[0] != "wheel:450" || in[1] != "wheel:450" {
			t.Errorf("inputs %v", in)
		}
		if ft.px < 100 || ft.px > 500 || ft.py < 200 || ft.py > 500 {
			t.Errorf("pointer (%v, %v) not over the frame", ft.px, ft.py)
		}
	})
	t.Run("a frame out of view is scrolled in first", func(t *testing.T) {
		ft := newFake()
		n := 0
		ft.h["cssRect"] = func([]any) any {
			if n++; n <= 2 {
				return []float64{100, 1500, 400, 300, 1200, 800, 200}
			}
			return inView
		}
		if _, err := (Driver{T: ft}).ClickCSS(ctx, "a.r", 0); err != nil {
			t.Fatal(err)
		}
		if in := ft.inputs(); len(in) != 2 || in[0] != "wheel:700" {
			t.Errorf("inputs %v", in)
		}
	})
	t.Run("errors pass through", func(t *testing.T) {
		boom := errors.New("boom")
		for _, c := range []struct {
			name string
			set  func(*fakeTab)
		}{
			{"eval", func(f *fakeTab) { f.evalErr["cssRect"] = boom }},
			{"wheel", func(f *fakeTab) { f.h["cssRect"] = box(2000); f.inErr["wheel"] = boom }},
			{"move", func(f *fakeTab) { f.h["cssRect"] = box(2000); f.inErr["move"] = boom }},
			{"click", func(f *fakeTab) { f.inErr["click"] = boom }},
		} {
			ft := newFake()
			c.set(ft)
			if _, err := (Driver{T: ft}).ClickCSS(ctx, "a.r", 0); !errors.Is(err, boom) {
				t.Errorf("%s: %v", c.name, err)
			}
		}
		cctx, cancel := context.WithCancel(ctx)
		cancel()
		ft := newFake()
		ft.h["cssRect"] = box(2000)
		if _, err := (Driver{T: ft}).ClickCSS(cctx, "a.r", 0); !errors.Is(err, context.Canceled) {
			t.Errorf("a cancelled scroll: %v", err)
		}
	})
}

func TestFrac(t *testing.T) {
	t.Parallel()
	keys := []string{"", "first_name", "email", "Submit", "e12", "q1opt"}
	for _, k := range keys {
		for salt := 0; salt < 4; salt++ {
			f := frac(k, salt)
			if f < 0 || f >= 1 {
				t.Errorf("frac(%q, %d) = %v, out of [0,1)", k, salt, f)
			}
			if f != frac(k, salt) {
				t.Errorf("frac(%q, %d) not stable", k, salt)
			}
		}
	}
	// The click point varies with the key and with the axis (salt), so not every element is hit dead centre.
	if frac("first_name", 1) == frac("first_name", 2) && frac("email", 1) == frac("email", 2) {
		t.Error("salt does not change the fraction")
	}
	seen := map[float64]bool{}
	for _, k := range keys {
		seen[frac(k, 1)] = true
	}
	if len(seen) < 3 {
		t.Errorf("frac barely varies across keys: %v", seen)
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
	s := js("cssRect", "a.r", 2)
	if !strings.HasPrefix(s, "(() => { const PG = window.__bfPage") || !strings.HasSuffix(s, `return PG.cssRect("a.r", 2); })()`) {
		t.Errorf("unexpected script shape: ...%s", s[len(s)-80:])
	}
	if got := js("hit", 12.5, 300.0); !strings.HasSuffix(got, `return PG.hit(12.5, 300); })()`) {
		t.Errorf("float args: ...%s", got[len(got)-40:])
	}
	// Selectors from the caller are data: quotes, backslashes and line separators are escaped, never
	// spliced into the code.
	hostile := "a\"); alert(1); (\"\\</script>\u2028"
	got := js("cssRect", hostile, 0)
	want, _ := json.Marshal(hostile)
	if !strings.HasSuffix(got, `return PG.cssRect(`+string(want)+`, 0); })()`) {
		t.Errorf("hostile arg not JSON-encoded: ...%s", got[len(got)-80:])
	}
}

// ClickWhere measures the first visible match the caller's function accepts and clicks inside it.
func TestClickWhere(t *testing.T) {
	t.Parallel()
	ft := newFake()
	var got []any
	ft.h["cssRect"] = func(args []any) any { got = args; return inView }
	ok, err := Driver{T: ft}.ClickWhere(context.Background(), "a.r", `e => e.textContent === 'two'`)
	if err != nil || !ok {
		t.Fatal(ok, err)
	}
	if len(got) != 3 || got[0] != "a.r" || got[1] != 0.0 || got[2] != "match:e => e.textContent === 'two'" {
		t.Errorf("cssRect args %v", got)
	}
	if in := ft.inputs(); len(in) != 1 || !strings.HasPrefix(in[0], "click:") {
		t.Errorf("inputs %v", in)
	}
	ft.h["cssRect"] = func([]any) any { return nil }
	if ok, err := (Driver{T: ft}).ClickWhere(context.Background(), "a.r", "e => false"); ok || err != nil {
		t.Errorf("no match: %v %v", ok, err)
	}
}
