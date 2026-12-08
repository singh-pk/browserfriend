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
func evaluates(t *testing.T, answer func(fake *fakeChrome, number int64, expression string) reply) (*fakeChrome, *atomic.Int64) {
	t.Helper()
	fake := newFake(t, nil)

	var count atomic.Int64

	fake.setHandle(func(message fakeMessage) (reply, bool) {
		if message.Method != "Runtime.evaluate" {
			return reply{}, false
		}

		expression, _ := message.Params["expression"].(string)

		return answer(fake, count.Add(1), expression), true
	})

	return fake, &count
}

// loaded fires the tab's load event, as a page that finished loading does.
func loaded(fake *fakeChrome) func() {
	return func() { fake.event("S1", "Page.loadEventFired", map[string]any{}) }
}

func TestWaitFor(t *testing.T) {
	t.Parallel()

	var (
		mutex          sync.Mutex
		lastExpression string
	)

	fake, _ := evaluates(t, func(_ *fakeChrome, _ int64, expression string) reply {
		mutex.Lock()
		lastExpression = expression
		mutex.Unlock()

		switch {
		case strings.Contains(expression, "NEVER"):
			return reply{result: map[string]any{"result": map[string]any{"type": "object", "subtype": "null", "value": nil}}}
		case strings.Contains(expression, "BROKEN"):
			return reply{err: "Internal error"}
		case strings.Contains(expression, "ODD"):
			return evaluated("not an object")
		}

		return reply{result: map[string]any{"result": map[string]any{"type": "object", "value": map[string]any{"n": 3}}}}
	})

	_, tab := newTab(t, fake)

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	var out struct {
		N int `json:"n"`
	}
	if ok, err := tab.WaitFor(ctx, "document.querySelector('#x')", &out); !ok || err != nil || out.N != 3 {
		t.Fatalf("WaitFor: %v %v %+v", ok, err, out)
	}

	mutex.Lock()
	sent := lastExpression
	mutex.Unlock()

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

	for _, test := range []struct {
		name        string
		loads       bool
		ok          bool
		evaluations int64
	}{
		{"page loads", true, true, 3},
		{"page never loads", false, false, 2},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			fake, count := evaluates(t, func(fake *fakeChrome, number int64, _ string) reply {
				if number > 2 {
					return evaluated("found")
				}

				// Both of Eval's attempts hit a destroyed context; the page then finishes loading, or not.
				response := reply{err: "Execution context was destroyed."}
				if number == 2 && test.loads {
					response.after = loaded(fake)
				}

				return response
			})

			_, tab := newTab(t, fake)

			ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
			defer cancel()

			if ok, err := tab.WaitFor(ctx, "NAV", nil); ok != test.ok || err != nil || count.Load() != test.evaluations {
				t.Errorf("%v %v after %d evaluations", ok, err, count.Load())
			}
		})
	}
}

// An evaluation cut short by the end of ctx is not an error: the wait just did not succeed.
func TestWaitForErrorAfterContextEnds(t *testing.T) {
	t.Parallel()
	fake, _ := evaluates(t, func(*fakeChrome, int64, string) reply { return reply{drop: true} })
	_, tab := newTab(t, fake)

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

	for _, test := range []struct {
		name        string
		err         string
		loads       bool
		evaluations int64
		bounds      time.Duration
	}{
		{"quiet page", "", false, 1, 5 * time.Second},
		{"keeps navigating", "Inspected target navigated or closed", true, 3, 5 * time.Second},
		{"navigates, never loads", "Inspected target navigated or closed", false, 1, 100 * time.Millisecond},
		{"other error", "Internal error", true, 1, 5 * time.Second},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			fake, count := evaluates(t, func(fake *fakeChrome, _ int64, expression string) reply {
				if !strings.Contains(expression, "setTimeout") || !strings.Contains(expression, "50") {
					t.Errorf("quiet script %s", expression)
				}

				if test.err == "" {
					return reply{}
				}

				response := reply{err: test.err}
				if test.loads {
					response.after = loaded(fake)
				}

				return response
			})

			_, tab := newTab(t, fake)

			ctx, cancel := context.WithTimeout(context.Background(), test.bounds)
			defer cancel()

			tab.Settle(ctx, 50*time.Millisecond)

			if count.Load() != test.evaluations {
				t.Errorf("%d evaluations, want %d", count.Load(), test.evaluations)
			}
		})
	}
}

// ScrollEnd: a navigation ends the wait without error; other errors are returned.
func TestScrollEnd(t *testing.T) {
	t.Parallel()

	for _, test := range []struct{ name, err, want string }{
		{"scroll over", "", ""},
		{"navigated", "Inspected target navigated or closed", ""},
		{"other error", "Internal error", "Internal error"},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			fake, _ := evaluates(t, func(_ *fakeChrome, _ int64, expression string) reply {
				if !strings.Contains(expression, "scrollend") {
					t.Errorf("scroll script %s", expression)
				}

				return reply{err: test.err}
			})

			_, tab := newTab(t, fake)

			err := tab.ScrollEnd(testContext(t))
			if test.want == "" && err != nil || test.want != "" && (err == nil || !strings.Contains(err.Error(), test.want)) {
				t.Errorf("%v, want %q", err, test.want)
			}
		})
	}
}

func TestNavigated(t *testing.T) {
	t.Parallel()

	for message, want := range map[string]bool{
		"Cannot find context with specified id": true,
		"Execution context was destroyed.":      true,
		"Inspected target navigated or closed":  true,
		"Internal error":                        false,
	} {
		if navigated(errors.New(message)) != want {
			t.Errorf("navigated(%q) != %v", message, want)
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

	if remaining := remainingMS(ctx); remaining < 1500 || remaining > 2000 {
		t.Errorf("remaining %d ms", remaining)
	}

	past, cancelPast := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
	defer cancelPast()

	if remainingMS(past) != 1 {
		t.Error("a passed deadline still gives the page 1 ms")
	}
}

// Against a real Chrome: ScrollEnd answers in a background tab, where Chrome draws no frames, and on a
// page with nothing scrolling.
func TestScrollEndBackgroundTab(t *testing.T) {
	t.Parallel()
	browser := headless(t)

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	for _, background := range []bool{false, true} {
		tab, err := browser.NewTab(ctx, background)
		if err != nil {
			t.Fatal(err)
		}

		tab.Navigate(ctx, "data:text/html,"+url.PathEscape(`<div style="height:5000px">tall</div>`))

		start := time.Now()

		if err := tab.ScrollEnd(ctx); err != nil {
			t.Fatal(err)
		}

		if elapsed := time.Since(start); elapsed > time.Duration(scrollMaxMS+500)*time.Millisecond {
			t.Errorf("background %v: ScrollEnd took %v", background, elapsed)
		}

		tab.Close(ctx)
	}
}
