package cdp

import (
	"context"
	"errors"
	"fmt"
	"math"
	goruntime "runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/chromedp/cdproto/cdp/jsonv2"
	"golang.org/x/net/websocket"

	"github.com/singh-pk/browserfriend/humanize"
)

func connect(t *testing.T, f *fakeChrome) *Browser {
	t.Helper()
	b, err := Connect(context.Background(), f.ws, &Tabs{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { b.Close() })
	return b
}

func newTab(t *testing.T, f *fakeChrome) (*Browser, *Tab) {
	t.Helper()
	b := connect(t, f)
	b.SetTiming(Timing{Pace: 0, InputAckMs: 8000})
	tab, err := b.NewTab(context.Background(), true)
	if err != nil {
		t.Fatal(err)
	}
	return b, tab
}

func ctxT(t *testing.T) context.Context {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	t.Cleanup(cancel)
	return ctx
}

func TestCallMatchesRepliesByID(t *testing.T) {
	t.Parallel()
	f := newFake(t, func(m fakeMsg) (reply, bool) {
		switch m.Method {
		case "Test.slow":
			return reply{result: map[string]any{"n": 1}, delay: 80 * time.Millisecond}, true
		case "Test.fast":
			return reply{result: map[string]any{"n": 2}}, true
		}
		return reply{}, false
	})
	b := connect(t, f)
	var slow struct {
		N int `json:"n"`
	}
	var slowErr error
	var wg sync.WaitGroup
	wg.Add(1)
	go func() { defer wg.Done(); slowErr = b.Call(ctxT(t), "Test.slow", map[string]any{"x": 1}, &slow) }()
	f.waitFor("Test.slow", 1)
	var fast struct {
		N int `json:"n"`
	}
	if err := b.Call(ctxT(t), "Test.fast", nil, &fast); err != nil || fast.N != 2 {
		t.Fatalf("fast: %v %+v", err, fast)
	}
	wg.Wait()
	if slowErr != nil || slow.N != 1 {
		t.Fatalf("slow: %v %+v (answered out of order, must still match by id)", slowErr, slow)
	}
	s, fa := f.calls("Test.slow")[0], f.calls("Test.fast")[0]
	if s.ID == fa.ID || s.Params["x"] != 1.0 || fa.Params != nil || s.SessionID != "" {
		t.Errorf("messages %+v %+v", s, fa)
	}
	// A nil result target ignores the result.
	if err := b.Call(ctxT(t), "Test.fast", nil, nil); err != nil {
		t.Error(err)
	}
}

func TestCallErrors(t *testing.T) {
	t.Parallel()
	f := newFake(t, func(m fakeMsg) (reply, bool) {
		switch m.Method {
		case "Test.refused":
			return reply{err: "Not allowed"}, true
		case "Test.never":
			return reply{drop: true}, true
		}
		return reply{}, false
	})
	b := connect(t, f)
	if err := b.Call(ctxT(t), "Test.refused", nil, nil); err == nil || err.Error() != "Test.refused: Not allowed (-32000)" {
		t.Errorf("protocol error: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	if err := b.Call(ctx, "Test.never", nil, nil); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("unanswered: %v", err)
	}
	b.mu.Lock()
	n := len(b.pending)
	b.mu.Unlock()
	if n != 0 {
		t.Errorf("%d pending calls left after timeout", n)
	}
	if err := b.Call(ctxT(t), "Test.bad", map[string]any{"c": make(chan int)}, nil); err == nil {
		t.Error("unencodable params accepted")
	}
}

func TestNonTextFramesAreSkipped(t *testing.T) {
	t.Parallel()
	f := newFake(t, nil)
	b := connect(t, f)
	f.waitForConn(t, b)
	f.wmu.Lock()
	websocket.Message.Send(f.conn, []byte{1, 2, 3}) // a binary frame
	f.wmu.Unlock()
	if err := b.Call(ctxT(t), "Test.ping", nil, nil); err != nil || b.Closed() {
		t.Fatalf("connection must survive a binary frame: %v", err)
	}
}

// waitForConn makes sure the server side has the connection (Connect returns before serve runs).
func (f *fakeChrome) waitForConn(t *testing.T, b *Browser) {
	t.Helper()
	if err := b.Call(ctxT(t), "Test.hello", nil, nil); err != nil {
		t.Fatal(err)
	}
}

func TestConnectionClosed(t *testing.T) {
	t.Parallel()
	f := newFake(t, func(m fakeMsg) (reply, bool) {
		if m.Method == "Test.hang" {
			return reply{drop: true}, true
		}
		return reply{}, false
	})
	b := connect(t, f)
	f.waitForConn(t, b)
	if b.Closed() {
		t.Fatal("closed too early")
	}
	errc := make(chan error, 1)
	go func() { errc <- b.Call(context.Background(), "Test.hang", nil, nil) }()
	f.waitFor("Test.hang", 1)
	f.close()
	select {
	case err := <-errc:
		if !errors.Is(err, ErrClosed) {
			t.Errorf("pending call: %v, want ErrClosed", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("pending call not released when the connection closed")
	}
	<-b.closed
	if !b.Closed() {
		t.Error("Closed() false after close")
	}
	if err := b.Call(ctxT(t), "Test.after", nil, nil); !errors.Is(err, ErrClosed) {
		t.Errorf("call after close: %v", err)
	}
}

func TestConnectFails(t *testing.T) {
	t.Parallel()
	f := newFake(t, nil)
	f.srv.Close()
	if _, err := Connect(ctxT(t), f.ws, &Tabs{}); err == nil {
		t.Error("connected to a closed server")
	}
	if _, err := Open(ctxT(t), f.ws, Background, &Tabs{}); err == nil {
		t.Error("opened a session on a closed server")
	}
}

func TestNewTabAttachesWithoutRuntime(t *testing.T) {
	t.Parallel()
	f := newFake(t, nil)
	b, tab := newTab(t, f)
	if tab.TargetID != "T1" || tab.Session != "S1" {
		t.Fatalf("tab %s/%s", tab.TargetID, tab.Session)
	}
	ct := f.calls("Target.createTarget")[0]
	at := f.calls("Target.attachToTarget")[0]
	if ct.Params["background"] != true || ct.Params["url"] != "about:blank" || at.Params["targetId"] != "T1" || at.Params["flatten"] != true {
		t.Errorf("create %+v attach %+v", ct.Params, at.Params)
	}
	if pe := f.calls("Page.enable"); len(pe) != 1 || pe[0].SessionID != "S1" {
		t.Errorf("Page.enable %+v", pe)
	}
	for _, m := range f.methods() {
		if strings.HasPrefix(m, "Runtime.enable") || strings.HasPrefix(m, "Log.") || strings.HasPrefix(m, "Console.") {
			t.Errorf("sent %s: pages can detect it", m)
		}
	}
	if x, y := tab.Pointer(); x != 200 || y != 200 {
		t.Errorf("start pointer %v,%v", x, y)
	}
	tab.SetPointer(3, 4)
	if x, y := tab.Pointer(); x != 3 || y != 4 {
		t.Errorf("SetPointer %v,%v", x, y)
	}

	if err := tab.Detach(ctxT(t)); err != nil {
		t.Fatal(err)
	}
	if d := f.calls("Target.detachFromTarget"); len(d) != 1 || d[0].Params["sessionId"] != "S1" {
		t.Errorf("detach %+v", d)
	}
	b.mu.Lock()
	n := len(b.tabs)
	b.mu.Unlock()
	if n != 0 {
		t.Error("detached tab still routed")
	}

	again, err := b.Attach(ctxT(t), "T1")
	if err != nil || again.Session != "S1" {
		t.Fatalf("attach again: %v", err)
	}
	if err := again.Close(ctxT(t)); err != nil || f.calls("Target.closeTarget")[0].Params["targetId"] != "T1" {
		t.Errorf("close: %v %v", err, f.calls("Target.closeTarget"))
	}
}

func TestNewWindow(t *testing.T) {
	t.Parallel()
	f := newFake(t, nil)
	b := connect(t, f)
	if _, err := b.NewWindow(ctxT(t)); err != nil {
		t.Fatal(err)
	}
	if p := f.calls("Target.createTarget")[0].Params; p["newWindow"] != true || p["background"] != nil {
		t.Errorf("create params %v", p)
	}
}

func TestNewTabFailuresCleanUp(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name    string
		failing string
		cleanup string // command that must follow the failure, "" for none
	}{
		{"create refused", "Target.createTarget", ""},
		{"attach refused", "Target.attachToTarget", "Target.closeTarget"},
		{"page enable refused", "Page.enable", "Target.detachFromTarget"},
	}
	for _, c := range cases {
		for _, window := range []bool{false, true} {
			f := newFake(t, func(m fakeMsg) (reply, bool) {
				if m.Method == c.failing {
					return reply{err: "nope"}, true
				}
				return reply{}, false
			})
			b := connect(t, f)
			var err error
			if window {
				_, err = b.NewWindow(ctxT(t))
			} else {
				_, err = b.NewTab(ctxT(t), false)
			}
			if err == nil || !strings.Contains(err.Error(), "nope") {
				t.Errorf("%s (window %v): %v", c.name, window, err)
			}
			if c.cleanup != "" && len(f.calls(c.cleanup)) != 1 {
				t.Errorf("%s (window %v): no %s after the failure: %v", c.name, window, c.cleanup, f.methods())
			}
		}
	}
}

func TestEventsReachOnlyTheirTab(t *testing.T) {
	t.Parallel()
	f := newFake(t, nil)
	_, tab := newTab(t, f)
	got := make(chan string, 10)
	tab.On(func(method string, params jsonv2.Value) {
		var p struct {
			N int `json:"n"`
		}
		Decode(params, &p)
		got <- fmt.Sprintf("%s:%d", method, p.N)
	})
	f.event("OTHER", "Test.event", map[string]any{"n": 1})
	f.event("", "Test.event", map[string]any{"n": 2})
	f.event("S1", "Test.event", map[string]any{"n": 3})
	select {
	case e := <-got:
		if e != "Test.event:3" {
			t.Errorf("first event to reach the tab: %s", e)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("event not delivered")
	}
	select {
	case e := <-got:
		t.Errorf("unexpected event %s", e)
	case <-time.After(30 * time.Millisecond):
	}
}

func TestDialogsAreAnswered(t *testing.T) {
	t.Parallel()
	f := newFake(t, nil)
	_, tab := newTab(t, f)
	f.event("S1", "Page.javascriptDialogOpening", map[string]any{"type": "confirm", "message": "Leave site?"})
	f.event("S1", "Page.javascriptDialogOpening", map[string]any{"type": "alert", "message": "Saved"})
	h := f.waitFor("Page.handleJavaScriptDialog", 2)
	accepted := map[any]int{}
	for _, m := range h {
		accepted[m.Params["accept"]]++
		if m.SessionID != "S1" {
			t.Errorf("answered on session %q", m.SessionID)
		}
	}
	if accepted[true] != 1 || accepted[false] != 1 {
		t.Errorf("an alert is accepted and a confirm declined: %v", accepted)
	}
	if d := tab.Dialogs(); strings.Join(d, "|") != "confirm: Leave site?|alert: Saved" {
		t.Errorf("dialogs %q", d)
	}
	if d := tab.Dialogs(); d != nil {
		t.Errorf("Dialogs must clear: %q", d)
	}
}

func TestNavigate(t *testing.T) {
	t.Parallel()
	f := newFake(t, nil)
	f.handle = func(m fakeMsg) (reply, bool) {
		if m.Method != "Page.navigate" {
			return reply{}, false
		}
		switch m.Params["url"] {
		case "https://bad.test/":
			return reply{result: map[string]any{"frameId": "F2", "errorText": "net::ERR_NAME_NOT_RESOLVED"}}, true
		case "https://slow.test/":
			return reply{result: map[string]any{"frameId": "F3"}}, true // never loads
		}
		return reply{result: map[string]any{"frameId": "F9"}, after: func() { f.event("S1", "Page.loadEventFired", map[string]any{}) }}, true
	}
	_, tab := newTab(t, f)
	// A stale load event from before the navigation must not end the wait early.
	tab.loaded <- struct{}{}
	if err := tab.Navigate(ctxT(t), "https://ok.test/"); err != nil {
		t.Fatal(err)
	}
	if tab.frame != "F9" {
		t.Errorf("frame %q", tab.frame)
	}
	if err := tab.Navigate(ctxT(t), "https://bad.test/"); err == nil || !strings.Contains(err.Error(), "ERR_NAME_NOT_RESOLVED") {
		t.Errorf("navigation error: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Millisecond)
	defer cancel()
	if err := tab.Navigate(ctx, "https://slow.test/"); err != nil {
		t.Errorf("a committed page that never fires load is not an error: %v", err)
	}
	f.handle = func(m fakeMsg) (reply, bool) { return reply{err: "Target closed"}, m.Method == "Page.navigate" }
	if err := tab.Navigate(ctxT(t), "https://x.test/"); err == nil {
		t.Error("refused navigation must fail")
	}
}

func TestEvalUsesOneIsolatedWorld(t *testing.T) {
	t.Parallel()
	f := newFake(t, func(m fakeMsg) (reply, bool) {
		if m.Method == "Runtime.evaluate" {
			if m.Params["contextId"] != 7.0 || m.Params["returnByValue"] != true || m.Params["awaitPromise"] != true {
				return reply{err: fmt.Sprintf("bad params %v", m.Params)}, true
			}
			return reply{result: map[string]any{"result": map[string]any{"type": "object", "value": []any{"a", 1}}}}, true
		}
		return reply{}, false
	})
	_, tab := newTab(t, f)
	var out []any
	if err := tab.Eval(ctxT(t), "[1]", &out); err != nil || fmt.Sprint(out) != "[a 1]" {
		t.Fatalf("eval: %v %v", err, out)
	}
	if err := tab.Eval(ctxT(t), "1", nil); err != nil {
		t.Fatal(err)
	}
	w := f.calls("Page.createIsolatedWorld")
	if len(w) != 1 || len(f.calls("Page.getFrameTree")) != 1 || w[0].Params["frameId"] != "F1" || w[0].Params["worldName"] != tab.worldName() {
		t.Fatalf("world made once per document: %v", w)
	}
	if strings.Contains(tab.worldName(), string(tab.TargetID)) || len(tab.worldName()) != 13 {
		t.Errorf("world name %q leaks the target id or has an odd shape", tab.worldName())
	}

	// A new top-level document drops the world; a subframe navigation does not.
	f.event("S1", "Page.frameNavigated", map[string]any{"frame": map[string]any{"id": "SUB", "parentId": "F1", "loaderId": "L", "url": "x", "securityOrigin": "x", "mimeType": "text/html"}})
	f.event("S1", "Page.frameNavigated", map[string]any{"frame": map[string]any{"id": "F2", "loaderId": "L", "url": "x", "securityOrigin": "x", "mimeType": "text/html"}})
	deadline := time.Now().Add(2 * time.Second)
	for {
		tab.mu.Lock()
		w, fr := tab.world, tab.frame
		tab.mu.Unlock()
		if w == 0 && fr == "F2" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("world %d frame %q after navigation", w, fr)
		}
		time.Sleep(5 * time.Millisecond)
	}
	if err := tab.Eval(ctxT(t), "1", nil); err != nil {
		t.Fatal(err)
	}
	w = f.calls("Page.createIsolatedWorld")
	if len(w) != 2 || w[1].Params["frameId"] != "F2" || len(f.calls("Page.getFrameTree")) != 1 {
		t.Errorf("new world in the new frame: %v", w)
	}
}

func TestEvalErrors(t *testing.T) {
	t.Parallel()
	var evals int
	mode := ""
	f := newFake(t, func(m fakeMsg) (reply, bool) {
		if m.Method != "Runtime.evaluate" {
			return reply{}, false
		}
		evals++
		switch mode {
		case "exception":
			return reply{result: map[string]any{"result": map[string]any{"type": "object"},
				"exceptionDetails": map[string]any{"exceptionId": 1, "text": "Uncaught", "lineNumber": 0, "columnNumber": 0,
					"exception": map[string]any{"type": "object", "description": "ReferenceError: x is not defined"}}}}, true
		case "exception-text":
			return reply{result: map[string]any{"result": map[string]any{"type": "object"},
				"exceptionDetails": map[string]any{"exceptionId": 1, "text": "Uncaught SyntaxError", "lineNumber": 0, "columnNumber": 0}}}, true
		case "stale-once":
			if evals == 1 {
				return reply{err: "Cannot find context with specified id"}, true
			}
		case "stale":
			return reply{err: "Cannot find context with specified id"}, true
		case "other":
			return reply{err: "Internal error"}, true
		}
		return reply{}, false
	})
	_, tab := newTab(t, f)
	check := func(m string, wantErr string, wantEvals int) {
		t.Helper()
		mode, evals = m, 0
		err := tab.Eval(ctxT(t), "x", nil)
		if (wantErr == "" && err != nil) || (wantErr != "" && (err == nil || !strings.Contains(err.Error(), wantErr))) {
			t.Errorf("%s: %v, want %q", m, err, wantErr)
		}
		if evals != wantEvals {
			t.Errorf("%s: %d evaluations, want %d", m, evals, wantEvals)
		}
	}
	check("exception", "script error: ReferenceError: x is not defined", 1)
	check("exception-text", "script error: Uncaught SyntaxError", 1)
	check("stale-once", "", 2)
	check("stale", "Cannot find context", 2)
	check("other", "Internal error", 1)
	if n := len(f.calls("Page.createIsolatedWorld")); n != 3 {
		t.Errorf("a stale context makes a new world: %d worlds", n)
	}

	f.handle = func(m fakeMsg) (reply, bool) { return reply{err: "no frame"}, m.Method == "Page.getFrameTree" }
	tab.mu.Lock()
	tab.world, tab.frame = 0, ""
	tab.mu.Unlock()
	if err := tab.Eval(ctxT(t), "x", nil); err == nil || !strings.Contains(err.Error(), "no frame") {
		t.Errorf("frame tree error: %v", err)
	}
	f.handle = func(m fakeMsg) (reply, bool) { return reply{err: "no world"}, m.Method == "Page.createIsolatedWorld" }
	if err := tab.Eval(ctxT(t), "x", nil); err == nil || !strings.Contains(err.Error(), "no world") {
		t.Errorf("world error: %v", err)
	}
}

func TestMainWorldAndRuntimeProbe(t *testing.T) {
	t.Parallel()
	var value any = "hello"
	var expr string
	f := newFake(t, func(m fakeMsg) (reply, bool) {
		if m.Method == "Runtime.evaluate" {
			expr, _ = m.Params["expression"].(string)
			return reply{result: map[string]any{"result": map[string]any{"type": "string", "value": value}}}, true
		}
		return reply{}, false
	})
	_, tab := newTab(t, f)
	v, err := tab.MainWorld(ctxT(t), `done("hello")`)
	if err != nil || v != "hello" {
		t.Fatalf("MainWorld: %q %v", v, err)
	}
	if !strings.Contains(expr, "createElement('script')") || !strings.Contains(expr, `done(\"hello\")`) {
		t.Errorf("expression does not run the code as a page script: %s", expr)
	}
	value = nil
	if _, err := tab.MainWorld(ctxT(t), "done(1)"); err == nil || !strings.Contains(err.Error(), "did not run") {
		t.Errorf("blocked script: %v", err)
	}
	for _, c := range []struct {
		v    any
		want bool
	}{{"true", true}, {"false", false}} {
		value = c.v
		if w, err := tab.RuntimeWatched(ctxT(t)); err != nil || w != c.want {
			t.Errorf("RuntimeWatched with %v: %v %v", c.v, w, err)
		}
	}
	value = nil
	if _, err := tab.RuntimeWatched(ctxT(t)); err == nil {
		t.Error("RuntimeWatched must fail when the probe does not run")
	}
	// HTML-escaped, so the code cannot close the script element it is put in.
	if JS(`a"b</script>`) != `"a\"b\u003c/script\u003e"` || JS([]any{1, "x"}) != `[1,"x"]` {
		t.Errorf("JS %s", JS(`a"b</script>`))
	}
	defer func() {
		if recover() == nil {
			t.Error("JS of a value JSON can't hold did not panic")
		}
	}()
	JS(make(chan int))
}

func TestSetFiles(t *testing.T) {
	t.Parallel()
	object := "O1"
	f := newFake(t, func(m fakeMsg) (reply, bool) {
		if m.Method == "Runtime.evaluate" {
			r := map[string]any{"type": "object"}
			if object != "" {
				r["objectId"] = object
			}
			return reply{result: map[string]any{"result": r}}, true
		}
		return reply{}, false
	})
	_, tab := newTab(t, f)
	if err := tab.SetFiles(ctxT(t), "document.querySelector('input[type=file]')", []string{"/tmp/cv.pdf"}); err != nil {
		t.Fatal(err)
	}
	set := f.calls("DOM.setFileInputFiles")
	if len(set) != 1 || set[0].Params["objectId"] != "O1" || fmt.Sprint(set[0].Params["files"]) != "[/tmp/cv.pdf]" {
		t.Errorf("setFileInputFiles %+v", set)
	}
	if r := f.calls("Runtime.releaseObject"); len(r) != 1 || r[0].Params["objectId"] != "O1" {
		t.Errorf("object not released: %+v", r)
	}
	ev := f.calls("Runtime.evaluate")[0]
	if ev.Params["returnByValue"] != nil {
		t.Error("SetFiles needs the object, not its value")
	}
	object = ""
	if err := tab.SetFiles(ctxT(t), "null", []string{"x"}); err == nil || err.Error() != "file input not found" {
		t.Errorf("missing input: %v", err)
	}
}

// inputs returns the Input.* commands sent so far, as compact strings.
func inputs(f *fakeChrome) []fakeMsg {
	var out []fakeMsg
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, m := range f.msgs {
		if strings.HasPrefix(m.Method, "Input.") {
			out = append(out, m)
		}
	}
	return out
}

func TestType(t *testing.T) {
	t.Parallel()
	f := newFake(t, nil)
	_, tab := newTab(t, f)
	if err := tab.Type(ctxT(t), "aB!é\n"); err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, m := range inputs(f) {
		p := m.Params
		if m.Method == "Input.insertText" {
			got = append(got, "text:"+p["text"].(string))
			continue
		}
		got = append(got, fmt.Sprintf("%s %v %v %v mod%v %q", p["type"], p["key"], p["code"], p["windowsVirtualKeyCode"], p["modifiers"], p["text"]))
	}
	want := []string{
		`keyDown a KeyA 65 mod0 "a"`, `keyUp a KeyA 65 mod0 %!q(<nil>)`,
		`keyDown B KeyB 66 mod8 "B"`, `keyUp B KeyB 66 mod8 %!q(<nil>)`,
		`keyDown ! Digit1 49 mod8 "!"`, `keyUp ! Digit1 49 mod8 %!q(<nil>)`,
		`text:é`,
		`keyDown Enter Enter 13 mod8 "\r"`, `keyUp Enter Enter 13 mod8 %!q(<nil>)`,
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("key events:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// TestTypeExactText: whatever the timing, the keys sent spell exactly the text, with no correction.
func TestTypeExactText(t *testing.T) {
	t.Parallel()
	f := newFake(t, nil)
	_, tab := newTab(t, f)
	want := "Hello, I am Asha. I've led 12 teams (payments & search) — \"ok\" 100%? Yes!\nThanks."
	for range 2 { // a second field in the same session
		if err := tab.Type(ctxT(t), want); err != nil {
			t.Fatal(err)
		}
	}
	var b strings.Builder
	for _, m := range inputs(f) {
		switch {
		case m.Method == "Input.insertText":
			b.WriteString(m.Params["text"].(string))
		case m.Params["type"] == "keyDown":
			b.WriteString(strings.ReplaceAll(m.Params["text"].(string), "\r", "\n"))
		}
	}
	if b.String() != want+want {
		t.Errorf("typed %q, want %q twice", b.String(), want)
	}
}

func TestKeyDefs(t *testing.T) {
	t.Parallel()
	cases := []struct {
		r     rune
		key   string
		code  string
		vk    int
		shift bool
	}{
		{'z', "z", "KeyZ", 90, false},
		{'Q', "Q", "KeyQ", 81, true},
		{'7', "7", "Digit7", 55, false},
		{' ', " ", "Space", 32, false},
		{'?', "?", "Slash", 191, true},
		{'@', "@", "Digit2", 50, true},
	}
	for _, c := range cases {
		d, ok := defOf(c.r)
		if !ok || d.key != c.key || d.code != c.code || d.vk != c.vk || d.shift != c.shift {
			t.Errorf("defOf(%q) = %+v %v", c.r, d, ok)
		}
	}
	for _, r := range []rune{'é', '₹', '😀', '\t'} {
		if _, ok := defOf(r); ok {
			t.Errorf("defOf(%q) has a US key", r)
		}
	}
}

func TestPressAndSelectAll(t *testing.T) {
	t.Parallel()
	f := newFake(t, nil)
	_, tab := newTab(t, f)
	for _, k := range []string{"Enter", "Space", "Tab"} {
		if err := tab.Press(ctxT(t), k); err != nil {
			t.Fatal(err)
		}
	}
	if err := tab.SelectAll(ctxT(t)); err != nil {
		t.Fatal(err)
	}
	in := inputs(f)
	if len(in) != 8 {
		t.Fatalf("%d input events", len(in))
	}
	if in[0].Params["text"] != "\r" || in[2].Params["text"] != " " || in[4].Params["text"] != nil || in[4].Params["key"] != "Tab" {
		t.Errorf("press texts: %v %v %v", in[0].Params, in[2].Params, in[4].Params)
	}
	mod := 2.0
	if goruntime.GOOS == "darwin" {
		mod = 4
	}
	sa := in[6].Params
	if sa["type"] != "rawKeyDown" || sa["modifiers"] != mod || fmt.Sprint(sa["commands"]) != "[selectAll]" || in[7].Params["type"] != "keyUp" {
		t.Errorf("select all %v / %v", sa, in[7].Params)
	}
}

func TestClickAndWheel(t *testing.T) {
	t.Parallel()
	f := newFake(t, nil)
	_, tab := newTab(t, f)
	if err := tab.Click(ctxT(t), 500, 300); err != nil {
		t.Fatal(err)
	}
	in := inputs(f)
	n := len(in)
	if n < 7 {
		t.Fatalf("only %d mouse events", n)
	}
	for _, m := range in[:n-2] {
		if m.Params["type"] != "mouseMoved" || m.SessionID != "S1" {
			t.Fatalf("path event %+v", m)
		}
	}
	last := in[n-3].Params
	if last["x"] != 500.0 || last["y"] != 300.0 {
		t.Errorf("path ends at %v,%v", last["x"], last["y"])
	}
	press, release := in[n-2].Params, in[n-1].Params
	if press["type"] != "mousePressed" || press["button"] != "left" || press["clickCount"] != 1.0 || press["x"] != 500.0 ||
		release["type"] != "mouseReleased" || release["buttons"] != 0.0 {
		t.Errorf("press %v release %v", press, release)
	}
	if x, y := tab.Pointer(); x != 500 || y != 300 {
		t.Errorf("pointer %v,%v", x, y)
	}

	before := len(inputs(f))
	if err := tab.Wheel(ctxT(t), -360); err != nil {
		t.Fatal(err)
	}
	wheel := inputs(f)[before:]
	sum := 0.0
	for _, m := range wheel {
		if m.Params["type"] != "mouseWheel" || m.Params["x"] != 500.0 {
			t.Errorf("wheel event %v", m.Params)
		}
		sum += m.Params["deltaY"].(float64)
	}
	if len(wheel) != 3 || math.Abs(sum+360) > 360*0.15+1e-9 {
		t.Errorf("%d wheel steps summing to %v, want 3 near -360", len(wheel), sum)
	}
}

func TestInputErrorsStopEarly(t *testing.T) {
	t.Parallel()
	f := newFake(t, func(m fakeMsg) (reply, bool) {
		return reply{err: "Target crashed"}, strings.HasPrefix(m.Method, "Input.")
	})
	_, tab := newTab(t, f)
	ctx := ctxT(t)
	for name, fn := range map[string]func() error{
		"click":  func() error { return tab.Click(ctx, 10, 10) },
		"type":   func() error { return tab.Type(ctx, "ab") },
		"insert": func() error { return tab.Type(ctx, "é") },
		"enter":  func() error { return tab.Type(ctx, "\n") },
		"press":  func() error { return tab.Press(ctx, "Tab") },
		"select": func() error { return tab.SelectAll(ctx) },
		"wheel":  func() error { return tab.Wheel(ctx, 100) },
	} {
		before := len(inputs(f))
		if err := fn(); err == nil || !strings.Contains(err.Error(), "Target crashed") {
			t.Errorf("%s: %v", name, err)
		}
		if n := len(inputs(f)) - before; n != 1 {
			t.Errorf("%s: %d events sent, want only the one that failed", name, n)
		}
	}
}

// A pause is drawn from its range and scaled by Pace; Pace 0 skips it; a cancelled ctx ends it.
func TestPause(t *testing.T) {
	t.Parallel()
	b := &Browser{}
	tab := &Tab{b: b}
	b.SetTiming(Timing{Pace: 2})
	start := time.Now()
	if err := tab.pause(context.Background(), humanize.Range{5, 6}); err != nil || time.Since(start) < 5*time.Millisecond {
		t.Errorf("pace 2: %v after %v", err, time.Since(start))
	}
	b.SetTiming(Timing{})
	start = time.Now()
	if err := tab.pause(context.Background(), humanize.Range{1000, 2000}); err != nil || time.Since(start) > 100*time.Millisecond {
		t.Errorf("pace 0: %v after %v", err, time.Since(start))
	}
	b.SetTiming(Timing{Pace: 1})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := tab.pause(ctx, humanize.Range{1000, 2000}); !errors.Is(err, context.Canceled) {
		t.Errorf("cancelled pause: %v", err)
	}
}

func TestSessionOpenAndClose(t *testing.T) {
	t.Parallel()
	if Background != 0 || Front != 1 || Window != 2 {
		t.Fatal("Where values changed")
	}
	f := newFake(t, nil)
	for _, c := range []struct {
		where      Where
		background any
		newWindow  any
	}{{Background, true, nil}, {Front, false, nil}, {Window, nil, true}} {
		s, err := Open(context.Background(), f.ws, c.where, &Tabs{})
		if err != nil {
			t.Fatal(err)
		}
		ct := f.calls("Target.createTarget")
		p := ct[len(ct)-1].Params
		if p["background"] != c.background || p["newWindow"] != c.newWindow {
			t.Errorf("where %d: create params %v", c.where, p)
		}
		before := len(f.calls("Target.closeTarget"))
		s.Close()
		s.Close()
		if n := len(f.calls("Target.closeTarget")) - before; n != 1 {
			t.Errorf("where %d: %d closeTarget for two Close calls", c.where, n)
		}
		<-s.Browser.closed
	}

	// Ending the context closes the session.
	ctx, cancel := context.WithCancel(context.Background())
	s, err := Open(ctx, f.ws, Front, &Tabs{})
	if err != nil {
		t.Fatal(err)
	}
	before := len(f.calls("Target.closeTarget"))
	cancel()
	select {
	case <-s.Browser.closed:
	case <-time.After(2 * time.Second):
		t.Fatal("session not closed when its context ended")
	}
	if n := len(f.calls("Target.closeTarget")) - before; n != 1 {
		t.Errorf("%d closeTarget after cancel", n)
	}
	s.Close() // still safe
}

func TestOpenFailureClosesConnection(t *testing.T) {
	t.Parallel()
	f := newFake(t, func(m fakeMsg) (reply, bool) {
		return reply{err: "no targets"}, m.Method == "Target.createTarget"
	})
	if _, err := Open(context.Background(), f.ws, Window, &Tabs{}); err == nil || !strings.Contains(err.Error(), "no targets") {
		t.Fatalf("open: %v", err)
	}
}

func TestQueue(t *testing.T) {
	t.Parallel()
	q := newQueue()
	q.push(event{Method: "a"})
	q.push(event{Method: "b"})
	got := make(chan string, 3)
	go func() {
		for {
			e, ok := q.pop()
			if !ok {
				close(got)
				return
			}
			got <- e.Method
		}
	}()
	if <-got != "a" || <-got != "b" {
		t.Fatal("order")
	}
	q.push(event{Method: "c"})
	if <-got != "c" {
		t.Fatal("pop must wake for a later push")
	}
	q.close()
	if _, ok := <-got; ok {
		t.Fatal("pop must end after close")
	}
	q.push(event{Method: "d"})
	if _, ok := q.pop(); ok {
		t.Error("push after close must be dropped")
	}
}

func TestRandomName(t *testing.T) {
	t.Parallel()
	a, b := randomName(), randomName()
	if a == b || len(a) != 13 || a[0] != 'w' {
		t.Errorf("names %q %q", a, b)
	}
	t1, t2 := &Tab{TargetID: "A"}, &Tab{TargetID: "B"}
	if t1.worldName() == t2.worldName() || t1.worldName() != (&Tab{TargetID: "A"}).worldName() {
		t.Error("world names must be stable per target and differ between targets")
	}
}
