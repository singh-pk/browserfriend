package cdp

import (
	"context"
	"errors"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// evaluates is a fake whose Runtime.evaluate is answered by answer, given the evaluation's number (from
// 1) and expression; it counts the evaluations.
func evaluates(t *testing.T, answer func(f *fakeChrome, n int64, expr string) reply) (*fakeChrome, *atomic.Int64) {
	t.Helper()
	f := newFake(t, nil)
	var n atomic.Int64
	f.setHandle(func(m fakeMsg) (reply, bool) {
		if m.Method != "Runtime.evaluate" {
			return reply{}, false
		}
		expr, _ := m.Params["expression"].(string)
		return answer(f, n.Add(1), expr), true
	})
	return f, &n
}

// loaded fires the tab's load event, as a page that finished loading does.
func loaded(f *fakeChrome) func() {
	return func() { f.event("S1", "Page.loadEventFired", map[string]any{}) }
}

func TestWaitFor(t *testing.T) {
	t.Parallel()
	var mu sync.Mutex
	var lastExpr string
	f, _ := evaluates(t, func(_ *fakeChrome, _ int64, expr string) reply {
		mu.Lock()
		lastExpr = expr
		mu.Unlock()
		switch {
		case strings.Contains(expr, "NEVER"):
			return reply{result: map[string]any{"result": map[string]any{"type": "object", "subtype": "null", "value": nil}}}
		case strings.Contains(expr, "BROKEN"):
			return reply{err: "Internal error"}
		case strings.Contains(expr, "ODD"):
			return evaluated("not an object")
		}
		return reply{result: map[string]any{"result": map[string]any{"type": "object", "value": map[string]any{"n": 3}}}}
	})
	_, tab := newTab(t, f)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	var out struct {
		N int `json:"n"`
	}
	if ok, err := tab.WaitFor(ctx, "document.querySelector('#x')", &out); !ok || err != nil || out.N != 3 {
		t.Fatalf("WaitFor: %v %v %+v", ok, err, out)
	}
	mu.Lock()
	sent := lastExpr
	mu.Unlock()
	if !strings.Contains(sent, "(document.querySelector('#x'))") || !strings.Contains(sent, "MutationObserver") {
		t.Errorf("wait script %s", sent)
	}
	if ok, err := tab.WaitFor(ctx, "1", nil); !ok || err != nil {
		t.Errorf("WaitFor without out: %v %v", ok, err)
	}
	if ok, err := tab.WaitFor(ctx, "NEVER", nil); ok || err != nil {
		t.Errorf("page-side timeout: %v %v", ok, err)
	}
	if ok, err := tab.WaitFor(ctx, "BROKEN", nil); ok || err == nil {
		t.Errorf("other errors are returned: %v %v", ok, err)
	}
	if ok, err := tab.WaitFor(ctx, "ODD", &out); !ok || err == nil {
		t.Errorf("a value that does not decode: %v %v", ok, err)
	}
	done, stop := context.WithCancel(context.Background())
	stop()
	if ok, err := tab.WaitFor(done, "1", nil); ok || err != nil {
		t.Errorf("ended context: %v %v", ok, err)
	}
}

// A navigation during the wait is followed once the new page loads; a page that never loads ends the
// wait with ctx.
func TestWaitForAcrossNavigation(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name  string
		loads bool
		ok    bool
		evals int64
	}{
		{"page loads", true, true, 3},
		{"page never loads", false, false, 2},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			f, n := evaluates(t, func(f *fakeChrome, n int64, _ string) reply {
				if n > 2 {
					return evaluated("found")
				}
				// Both of Eval's attempts hit a destroyed context; the page then finishes loading, or not.
				r := reply{err: "Execution context was destroyed."}
				if n == 2 && c.loads {
					r.after = loaded(f)
				}
				return r
			})
			_, tab := newTab(t, f)
			ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
			defer cancel()
			if ok, err := tab.WaitFor(ctx, "NAV", nil); ok != c.ok || err != nil || n.Load() != c.evals {
				t.Errorf("%v %v after %d evaluations", ok, err, n.Load())
			}
		})
	}
}

// An evaluation cut short by the end of ctx is not an error: the wait just did not succeed.
func TestWaitForErrorAfterContextEnds(t *testing.T) {
	t.Parallel()
	f, _ := evaluates(t, func(*fakeChrome, int64, string) reply { return reply{drop: true} })
	_, tab := newTab(t, f)
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if ok, err := tab.WaitFor(ctx, "1", nil); ok || err != nil {
		t.Errorf("%v %v", ok, err)
	}
}

// Settle waits for a quiet DOM once; a page that keeps navigating gets three tries, one that navigates
// and never loads ends with ctx, and other errors end it at once.
func TestSettle(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name   string
		err    string
		loads  bool
		evals  int64
		bounds time.Duration
	}{
		{"quiet page", "", false, 1, 5 * time.Second},
		{"keeps navigating", "Inspected target navigated or closed", true, 3, 5 * time.Second},
		{"navigates, never loads", "Inspected target navigated or closed", false, 1, 100 * time.Millisecond},
		{"other error", "Internal error", true, 1, 5 * time.Second},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			f, n := evaluates(t, func(f *fakeChrome, _ int64, expr string) reply {
				if !strings.Contains(expr, "setTimeout") || !strings.Contains(expr, "50") {
					t.Errorf("quiet script %s", expr)
				}
				if c.err == "" {
					return reply{}
				}
				r := reply{err: c.err}
				if c.loads {
					r.after = loaded(f)
				}
				return r
			})
			_, tab := newTab(t, f)
			ctx, cancel := context.WithTimeout(context.Background(), c.bounds)
			defer cancel()
			tab.Settle(ctx, 50*time.Millisecond)
			if n.Load() != c.evals {
				t.Errorf("%d evaluations, want %d", n.Load(), c.evals)
			}
		})
	}
}

// ScrollEnd: a navigation ends the wait without error; other errors are returned.
func TestScrollEnd(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ name, err, want string }{
		{"scroll over", "", ""},
		{"navigated", "Inspected target navigated or closed", ""},
		{"other error", "Internal error", "Internal error"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			f, _ := evaluates(t, func(_ *fakeChrome, _ int64, expr string) reply {
				if !strings.Contains(expr, "scrollend") {
					t.Errorf("scroll script %s", expr)
				}
				return reply{err: c.err}
			})
			_, tab := newTab(t, f)
			err := tab.ScrollEnd(ctxT(t))
			if c.want == "" && err != nil || c.want != "" && (err == nil || !strings.Contains(err.Error(), c.want)) {
				t.Errorf("%v, want %q", err, c.want)
			}
		})
	}
}

func TestNavigated(t *testing.T) {
	t.Parallel()
	for msg, want := range map[string]bool{
		"Cannot find context with specified id": true,
		"Execution context was destroyed.":      true,
		"Inspected target navigated or closed":  true,
		"Internal error":                        false,
	} {
		if navigated(errors.New(msg)) != want {
			t.Errorf("navigated(%q) != %v", msg, want)
		}
	}
}

func TestRemainingMS(t *testing.T) {
	t.Parallel()
	if remainingMS(context.Background()) != 60_000 {
		t.Error("no deadline: a minute")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if ms := remainingMS(ctx); ms < 1500 || ms > 2000 {
		t.Errorf("remaining %d ms", ms)
	}
	past, cancel2 := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
	defer cancel2()
	if remainingMS(past) != 1 {
		t.Error("a passed deadline still gives the page 1 ms")
	}
}

// Against a real Chrome: ScrollEnd answers in a background tab, where Chrome draws no frames, and on a
// page with nothing scrolling.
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
