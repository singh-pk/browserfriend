package cdp

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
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

// loaded fires the tab's DOMContentLoaded, as a new document that can be read does.
func loaded(fake *fakeChrome) func() {
	return func() { fake.event("S1", "Page.domContentEventFired", map[string]any{}) }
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
		}

		return reply{result: map[string]any{"result": map[string]any{"type": "object", "value": map[string]any{"n": 3}}}}
	})

	_, tab := newTab(t, fake)

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	if ok, err := tab.WaitFor(ctx, "document.querySelector('#x')"); !ok || err != nil {
		t.Fatalf("WaitFor: %v %v", ok, err)
	}

	mutex.Lock()
	sent := lastExpression
	mutex.Unlock()

	if !strings.Contains(sent, "(document.querySelector('#x'))") || !strings.Contains(sent, "MutationObserver") {
		t.Errorf("wait script %s", sent)
	}

	if ok, err := tab.WaitFor(ctx, "NEVER"); ok || err != nil {
		t.Errorf("page-side timeout: %v %v", ok, err)
	}

	if ok, err := tab.WaitFor(ctx, "BROKEN"); ok || err == nil {
		t.Errorf("other errors are returned: %v %v", ok, err)
	}

	done, stop := context.WithCancel(context.Background())
	stop()

	if ok, err := tab.WaitFor(done, "1"); ok || err != nil {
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

			if ok, err := tab.WaitFor(ctx, "NAV"); ok != test.ok || err != nil || count.Load() != test.evaluations {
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

	if ok, err := tab.WaitFor(ctx, "1"); ok || err != nil {
		t.Errorf("%v %v", ok, err)
	}
}

// Settle waits for a quiet DOM once; a page that keeps navigating gets three tries, one that navigates
// and never loads ends with ctx, and other errors end it at once. Only a page still changing at the cap
// reports so.
func TestSettle(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name        string
		err         string
		loads       bool
		evaluations int64
		bounds      time.Duration
		changing    bool
	}{
		{"quiet page", "", false, 1, 5 * time.Second, false},
		{"still changing", "", false, 1, 5 * time.Second, true},
		{"keeps navigating", "Inspected target navigated or closed", true, 6, 5 * time.Second, false}, // Eval tries twice
		{"navigates, never loads", "Inspected target navigated or closed", false, 2, 100 * time.Millisecond, false},
		{"other error", "Internal error", true, 1, 5 * time.Second, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			fake, count := evaluates(t, func(fake *fakeChrome, _ int64, expression string) reply {
				if !strings.Contains(expression, "setTimeout") || !strings.Contains(expression, "50") {
					t.Errorf("quiet script %s", expression)
				}

				if !strings.Contains(expression, "3000") {
					t.Errorf("no cap in %s", expression)
				}

				if test.err == "" {
					return reply{result: map[string]any{"result": map[string]any{"type": "boolean", "value": !test.changing}}}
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

			if changing := tab.Settle(ctx, 50*time.Millisecond); changing != test.changing {
				t.Errorf("changing %v, want %v", changing, test.changing)
			}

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

		tab.Open(ctx, "data:text/html,"+url.PathEscape(`<div style="height:5000px">tall</div>`))

		start := time.Now()

		if err := tab.ScrollEnd(ctx); err != nil {
			t.Fatal(err)
		}

		if elapsed := time.Since(start); elapsed > 2*time.Second {
			t.Errorf("background %v: ScrollEnd took %v", background, elapsed)
		}

		tab.Close(ctx)
	}
}

// The load event that follows an Open (which returned at DOMContentLoaded) is no signal for a later
// document: a wait that a navigation interrupts still waits for the new document.
func TestWaitAfterOpenIgnoresTheOpenedPagesLoad(t *testing.T) {
	t.Parallel()

	var evaluations atomic.Int64

	fake := newFake(t, nil)
	fake.setHandle(func(message fakeMessage) (reply, bool) {
		switch message.Method {
		case "Page.navigate":
			return reply{result: map[string]any{"frameId": "T1"}, after: loaded(fake)}, true
		case "Runtime.evaluate":
			evaluations.Add(1)
			return reply{err: "Execution context was destroyed."}, true
		}

		return reply{}, false
	})

	_, tab := newTab(t, fake)

	if err := tab.Open(testContext(t), "https://ok.test/"); err != nil {
		t.Fatal(err)
	}

	// The opened page finishes loading; the dialog after it marks when the tab has taken the load event.
	fake.event("S1", "Page.loadEventFired", map[string]any{})
	fake.event("S1", "Page.javascriptDialogOpening", map[string]any{"type": "alert", "message": "x"})
	fake.waitFor("Page.handleJavaScriptDialog", 1)

	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()

	if ok, err := tab.WaitFor(ctx, "1"); ok || err != nil || evaluations.Load() != 2 {
		t.Errorf("WaitFor: %v %v after %d evaluations, want one Eval (two attempts) then a wait for the new document", ok, err, evaluations.Load())
	}
}

// A condition on the document's state is checked again when that state changes, not only when the DOM
// does: readyState turns "complete" once a slow image arrives, with no DOM change at all.
func TestWaitForReadyState(t *testing.T) {
	t.Parallel()
	_, tab, ctx := chromeTab(t)

	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/slow.png" {
			time.Sleep(500 * time.Millisecond)
			w.WriteHeader(http.StatusNotFound)

			return
		}

		fmt.Fprint(w, `<!doctype html><p>Page</p><img src="/slow.png">`)
	}))
	defer site.Close()

	if err := tab.Open(ctx, site.URL); err != nil {
		t.Fatal(err)
	}

	waitCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	if ok, err := tab.WaitFor(waitCtx, `document.readyState === "complete"`); !ok || err != nil {
		t.Errorf("WaitFor = %v, %v: the load went unnoticed", ok, err)
	}
}

// latePages draw a field 300 ms after they load where an observer on the document alone sees nothing:
// inside a shadow root, inside one whose element is defined only when its script loads, inside a
// same-origin frame, and inside a frame that loads its page later.
var latePages = map[string]string{
	"/late":      `<!doctype html><div id=root></div><script>setTimeout(() => { root.innerHTML = '<input name=email>'; }, 300)</script>`,
	"/shadow":    `<!doctype html><div id=root></div><script>const shadow = root.attachShadow({ mode: 'open' }); setTimeout(() => { shadow.innerHTML = '<input name=email>'; }, 300)</script>`,
	"/defined":   `<!doctype html><x-form></x-form><script>setTimeout(() => { const script = document.createElement('script'); script.src = '/define.js'; document.head.append(script); }, 300)</script>`,
	"/define.js": `customElements.define('x-form', class extends HTMLElement { constructor() { super(); this.attachShadow({ mode: 'open' }).innerHTML = '<input name=email>'; } })`,
	"/frame":     `<!doctype html><iframe src="/late"></iframe>`,
	"/framenav":  `<!doctype html><iframe src="/empty"></iframe><script>setTimeout(() => { document.querySelector('iframe').src = '/late'; }, 100)</script>`,
	"/empty":     `<!doctype html><p>Nothing yet</p>`,
	"/ticker":    `<!doctype html><div id=root></div><script>const shadow = root.attachShadow({ mode: 'open' }); setInterval(() => { shadow.textContent = Date.now(); }, 100)</script>`,
}

// emailField finds the field anywhere on the page: in the document, its shadow roots and its frames.
const emailField = `(() => { const find = root => !!root.querySelector('[name=email]') || [...root.querySelectorAll('*')].some(element => (element.shadowRoot && find(element.shadowRoot)) || (element.contentDocument && find(element.contentDocument))); return find(document); })()`

func latePageServer(t *testing.T) *httptest.Server {
	t.Helper()

	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, ".js") {
			w.Header().Set("Content-Type", "text/javascript")
		}

		fmt.Fprint(w, latePages[r.URL.Path])
	}))
	t.Cleanup(site.Close)

	return site
}

// A field drawn after the page loads is seen as it comes, wherever on the page it is drawn, not when
// something else changes or the wait runs out.
func TestWaitForFieldDrawnLate(t *testing.T) {
	t.Parallel()
	browser, _, ctx := chromeTab(t)
	site := latePageServer(t)

	for _, path := range []string{"/late", "/shadow", "/defined", "/frame", "/framenav"} {
		tab, err := browser.NewTab(ctx, true)
		if err != nil {
			t.Fatal(err)
		}

		if err := tab.Open(ctx, site.URL+path); err != nil {
			t.Fatal(err)
		}

		waitCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
		start := time.Now()
		ok, err := tab.WaitFor(waitCtx, emailField)

		cancel()

		if !ok || err != nil || time.Since(start) > 1500*time.Millisecond {
			t.Errorf("%s: WaitFor = %v, %v after %v", path, ok, err, time.Since(start))
		}

		tab.Close(ctx)
	}
}

// A page that keeps changing inside a shadow root is not quiet.
func TestSettleSeesShadowRoots(t *testing.T) {
	t.Parallel()
	_, tab, ctx := chromeTab(t)
	site := latePageServer(t)

	if err := tab.Open(ctx, site.URL+"/ticker"); err != nil {
		t.Fatal(err)
	}

	if !tab.Settle(ctx, 500*time.Millisecond) {
		t.Error("Settle called a page that keeps changing quiet")
	}
}
