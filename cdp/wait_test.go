package cdp

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestWaitFor(t *testing.T) {
	t.Parallel()
	var evals int
	var lastExpr string
	f := newFake(t, nil)
	f.handle = func(m fakeMsg) (reply, bool) {
		if m.Method != "Runtime.evaluate" {
			return reply{}, false
		}
		evals++
		lastExpr, _ = m.Params["expression"].(string)
		switch {
		case strings.Contains(lastExpr, "NEVER"):
			return reply{result: map[string]any{"result": map[string]any{"type": "object", "subtype": "null", "value": nil}}}, true
		case strings.Contains(lastExpr, "BROKEN"):
			return reply{err: "Internal error"}, true
		case strings.Contains(lastExpr, "NAV") && evals <= 2:
			// Both of Eval's attempts hit a destroyed context; the page then finishes loading.
			r := reply{err: "Execution context was destroyed."}
			if evals == 2 {
				r.after = func() { f.event("S1", "Page.loadEventFired", map[string]any{}) }
			}
			return r, true
		}
		return reply{result: map[string]any{"result": map[string]any{"type": "object", "value": map[string]any{"n": 3}}}}, true
	}
	_, tab := newTab(t, f)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	var out struct {
		N int `json:"n"`
	}
	if ok, err := tab.WaitFor(ctx, "document.querySelector('#x')", &out); !ok || err != nil || out.N != 3 {
		t.Fatalf("WaitFor: %v %v %+v", ok, err, out)
	}
	if !strings.Contains(lastExpr, "(document.querySelector('#x'))") || !strings.Contains(lastExpr, "MutationObserver") {
		t.Errorf("wait script %s", lastExpr)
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
	evals = 0
	if ok, err := tab.WaitFor(ctx, "NAV", &out); !ok || err != nil || evals != 3 {
		t.Errorf("wait across a navigation: %v %v after %d evaluations", ok, err, evals)
	}
	done, stop := context.WithCancel(context.Background())
	stop()
	if ok, err := tab.WaitFor(done, "1", nil); ok || err != nil {
		t.Errorf("ended context: %v %v", ok, err)
	}
}

func TestSettleAndScrollEnd(t *testing.T) {
	t.Parallel()
	var evals int
	fail := ""
	f := newFake(t, nil)
	f.handle = func(m fakeMsg) (reply, bool) {
		if m.Method != "Runtime.evaluate" {
			return reply{}, false
		}
		evals++
		if fail != "" {
			return reply{err: fail, after: func() { f.event("S1", "Page.loadEventFired", map[string]any{}) }}, true
		}
		return reply{}, false
	}
	_, tab := newTab(t, f)
	ctx := ctxT(t)

	tab.Settle(ctx, 50*time.Millisecond)
	if evals != 1 {
		t.Errorf("quiet page: %d evaluations", evals)
	}
	// A page that keeps navigating is given three tries.
	fail, evals = "Inspected target navigated or closed", 0
	tab.Settle(ctx, 50*time.Millisecond)
	if evals != 3 {
		t.Errorf("navigating page: %d evaluations, want 3", evals)
	}
	if err := tab.ScrollEnd(ctx); err != nil {
		t.Errorf("a navigation ends a scroll wait without error: %v", err)
	}
	fail = "Internal error"
	evals = 0
	tab.Settle(ctx, 50*time.Millisecond)
	if evals != 1 {
		t.Errorf("other errors end Settle: %d evaluations", evals)
	}
	if err := tab.ScrollEnd(ctx); err == nil {
		t.Error("ScrollEnd must return other errors")
	}
	fail = ""
	if err := tab.ScrollEnd(ctx); err != nil {
		t.Error(err)
	}
}

func TestNavigatedAndRemaining(t *testing.T) {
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
