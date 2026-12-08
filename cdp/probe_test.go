package cdp

import (
	"strings"
	"sync"
	"testing"

	"github.com/chromedp/cdproto/target"
)

func TestMainWorldAndRuntimeProbe(t *testing.T) {
	t.Parallel()
	var mu sync.Mutex
	var value any = "hello"
	var expr string
	answer := func(v any) { mu.Lock(); value = v; mu.Unlock() }
	f := newFake(t, func(m fakeMsg) (reply, bool) {
		if m.Method != "Runtime.evaluate" {
			return reply{}, false
		}
		mu.Lock()
		defer mu.Unlock()
		expr, _ = m.Params["expression"].(string)
		if value == "fail" {
			return reply{err: "Internal error"}, true
		}
		return evaluated(value), true
	})
	_, tab := newTab(t, f)
	v, err := tab.MainWorld(ctxT(t), `done("hello")`)
	if err != nil || v != "hello" {
		t.Fatalf("MainWorld: %q %v", v, err)
	}
	mu.Lock()
	sent := expr
	mu.Unlock()
	if !strings.Contains(sent, "createElement('script')") || !strings.Contains(sent, `done(\"hello\")`) {
		t.Errorf("expression does not run the code as a page script: %s", sent)
	}
	answer(nil)
	if _, err := tab.MainWorld(ctxT(t), "done(1)"); err == nil || !strings.Contains(err.Error(), "did not run") {
		t.Errorf("blocked script: %v", err)
	}
	for _, c := range []struct {
		v    any
		want bool
	}{{"true", true}, {"false", false}} {
		answer(c.v)
		if w, err := tab.RuntimeWatched(ctxT(t)); err != nil || w != c.want {
			t.Errorf("RuntimeWatched with %v: %v %v", c.v, w, err)
		}
	}
	answer(nil)
	if _, err := tab.RuntimeWatched(ctxT(t)); err == nil {
		t.Error("RuntimeWatched must fail when the probe does not run")
	}
	answer("fail")
	if _, err := tab.MainWorld(ctxT(t), "done(1)"); err == nil || !strings.Contains(err.Error(), "Internal error") {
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
	b, tab, ctx := chromeTab(t)
	if w, err := tab.RuntimeWatched(ctx); err != nil || w {
		t.Fatalf("server tab looks watched: %v %v", w, err)
	}
	if err := tab.Eval(ctx, `window.__imMarker = 1`, nil); err != nil {
		t.Fatal(err)
	}
	if v, err := tab.MainWorld(ctx, `done(typeof window.__imMarker)`); err != nil || v != "undefined" {
		t.Fatalf("page sees the isolated world: %q %v", v, err)
	}
	// As automation libraries do.
	var att struct {
		SessionID target.SessionID `json:"sessionId"`
	}
	if err := b.Call(ctx, "Target.attachToTarget", map[string]any{"targetId": tab.TargetID, "flatten": true}, &att); err != nil {
		t.Fatal(err)
	}
	if err := b.call(ctx, att.SessionID, "Runtime.enable", nil, nil); err != nil {
		t.Fatal(err)
	}
	if w, err := tab.RuntimeWatched(ctx); err != nil || !w {
		t.Fatalf("Runtime.enable by another client not detected: %v %v", w, err)
	}
}
