package cdp

import (
	"strings"
	"sync"
	"testing"

	"github.com/chromedp/cdproto/target"
)

func TestMainWorldAndRuntimeProbe(t *testing.T) {
	t.Parallel()

	var (
		mutex      sync.Mutex
		value      any = "hello"
		expression string
	)

	answer := func(next any) { mutex.Lock(); value = next; mutex.Unlock() }
	fake := newFake(t, func(message fakeMessage) (reply, bool) {
		if message.Method != "Runtime.evaluate" {
			return reply{}, false
		}

		mutex.Lock()
		defer mutex.Unlock()

		expression, _ = message.Params["expression"].(string)

		if value == "fail" {
			return reply{err: "Internal error"}, true
		}

		return evaluated(value), true
	})

	_, tab := newTab(t, fake)

	result, err := tab.MainWorld(testContext(t), `done("hello")`)
	if err != nil || result != "hello" {
		t.Fatalf("MainWorld: %q %v", result, err)
	}

	mutex.Lock()
	sent := expression
	mutex.Unlock()

	if !strings.Contains(sent, "createElement('script')") || !strings.Contains(sent, `done(\"hello\")`) {
		t.Errorf("expression does not run the code as a page script: %s", sent)
	}

	answer(nil)

	if _, err := tab.MainWorld(testContext(t), "done(1)"); err == nil || !strings.Contains(err.Error(), "did not run") {
		t.Errorf("blocked script: %v", err)
	}

	for _, test := range []struct {
		value any
		want  bool
	}{{"true", true}, {"false", false}} {
		answer(test.value)

		if watched, err := tab.RuntimeWatched(testContext(t)); err != nil || watched != test.want {
			t.Errorf("RuntimeWatched with %v: %v %v", test.value, watched, err)
		}
	}

	answer(nil)

	if _, err := tab.RuntimeWatched(testContext(t)); err == nil {
		t.Error("RuntimeWatched must fail when the probe does not run")
	}

	answer("fail")

	if _, err := tab.MainWorld(testContext(t), "done(1)"); err == nil || !strings.Contains(err.Error(), "Internal error") {
		t.Errorf("a failed evaluation: %v", err)
	}
}

func TestQuoteJS(t *testing.T) {
	t.Parallel()
	// HTML-escaped, so the code cannot close the script element it is put in.
	if QuoteJS(`a"b</script>`) != `"a\"b\u003c/script\u003e"` || QuoteJS([]any{1, "x"}) != `[1,"x"]` {
		t.Errorf("JS %s", QuoteJS(`a"b</script>`))
	}

	defer func() {
		if recover() == nil {
			t.Error("JS of a value JSON can't hold did not panic")
		}
	}()

	QuoteJS(make(chan int))
}

// Against a real Chrome: the server's own tab does not look watched, its isolated world is invisible to
// the page, and a second client that turns Runtime on is detected.
func TestRuntimeProbe(t *testing.T) {
	t.Parallel()

	browser, tab, ctx := chromeTab(t)
	if watched, err := tab.RuntimeWatched(ctx); err != nil || watched {
		t.Fatalf("server tab looks watched: %v %v", watched, err)
	}

	if err := tab.Eval(ctx, `window.__imMarker = 1`, nil); err != nil {
		t.Fatal(err)
	}

	if result, err := tab.MainWorld(ctx, `done(typeof window.__imMarker)`); err != nil || result != "undefined" {
		t.Fatalf("page sees the isolated world: %q %v", result, err)
	}

	// As automation libraries do.
	var attached struct {
		SessionID target.SessionID `json:"sessionId"`
	}
	if err := browser.Call(ctx, "Target.attachToTarget", map[string]any{"targetId": tab.TargetID, "flatten": true}, &attached); err != nil {
		t.Fatal(err)
	}

	if err := browser.call(ctx, attached.SessionID, "Runtime.enable", nil, nil); err != nil {
		t.Fatal(err)
	}

	if watched, err := tab.RuntimeWatched(ctx); err != nil || !watched {
		t.Fatalf("Runtime.enable by another client not detected: %v %v", watched, err)
	}
}
