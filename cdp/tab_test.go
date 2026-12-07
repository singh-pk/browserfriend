package cdp

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/chromedp/cdproto/cdp/jsonv2"
)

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

// A tab that fails to open is cleaned up: closed when it cannot be attached, detached when it cannot be
// set up, and forgotten by the registry either way.
func TestNewTabFailuresCleanUp(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name    string
		failing string
		cleanup string // command that must follow the failure, "" for none
	}{
		{"create refused", "Target.createTarget", ""},
		{"attach refused", "Target.attachToTarget", "Target.closeTarget"},
		{"page enable refused", "Page.enable", "Target.detachFromTarget"},
		{"focus emulation refused", "Emulation.setFocusEmulationEnabled", "Target.detachFromTarget"},
	} {
		for _, window := range []bool{false, true} {
			f := newFake(t, refuse(c.failing, "nope"))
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
			if c.failing == "Target.attachToTarget" {
				if got := b.opened.take(b.ws); len(got) != 0 {
					t.Errorf("%s (window %v): still recorded %v", c.name, window, got)
				}
			}
		}
	}
}

// A page opens as a tab in the current window, a second one in use gets a window of its own, and none
// takes the person's focus.
func TestNewPageUsesCurrentWindowUnlessBusy(t *testing.T) {
	t.Parallel()
	f, gone := pageWorld(t)
	b := connect(t, f)
	created := func(i int) map[string]any { return f.calls("Target.createTarget")[i].Params }

	first, err := b.NewPage(ctxT(t))
	if err != nil {
		t.Fatal(err)
	}
	if p := created(0); p["newWindow"] != nil || p["background"] != false || p["focus"] != false {
		t.Errorf("first page should be a tab in the current window without focus: %v", p)
	}
	if _, err := b.NewPage(ctxT(t)); err != nil {
		t.Fatal(err)
	}
	if p := created(1); p["newWindow"] != true || p["focus"] != false {
		t.Errorf("second page in use should get its own window without focus: %v", p)
	}

	// Closing both frees the current window again; so does the person closing a tab by hand.
	first.Close(ctxT(t))
	gone("T2")
	third, err := b.NewPage(ctxT(t))
	if err != nil {
		t.Fatal(err)
	}
	if p := created(2); p["newWindow"] != nil || p["focus"] != false {
		t.Errorf("with nothing in use the page should be a tab again: %v", p)
	}
	if _, err := b.NewWindow(ctxT(t)); err != nil {
		t.Fatal(err)
	}
	if p := created(3); p["newWindow"] != true || p["focus"] != false {
		t.Errorf("NewWindow must not take focus: %v", p)
	}
	third.Close(ctxT(t))

	// Background tabs (reading, printing) never count as in use.
	if _, err := b.NewTab(ctxT(t), true); err != nil {
		t.Fatal(err)
	}
	if p := created(4); p["focus"] != nil {
		t.Errorf("a background tab takes no focus option: %v", p)
	}
	// T4, the window opened above, is still in use, so the next page gets a window; once it closes, a tab.
	if _, err := b.NewPage(ctxT(t)); err != nil {
		t.Fatal(err)
	}
	if p := created(5); p["newWindow"] != true {
		t.Errorf("the open window T4 is in use (the background tab is not): %v", p)
	}
	gone("T4")
	gone("T6")
	if _, err := b.NewPage(ctxT(t)); err != nil {
		t.Fatal(err)
	}
	if p := created(6); p["newWindow"] != nil {
		t.Errorf("only a background tab is open, so the page should be a tab: %v", p)
	}
}

// Show restores a minimised window in place and never brings a tab forward: a tab hidden behind
// another tab of its window is reported, not raised over the person's work.
func TestShowNeverTakesFocus(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		state, visibility string
		restore, hidden   bool
		fails             bool
	}{
		{"normal", "visible", false, false, false},
		{"minimized", "visible", true, false, false},
		{"normal", "hidden", false, true, false},
		{"normal", "unreadable", false, false, true},
	} {
		f := newFake(t, func(m fakeMsg) (reply, bool) {
			switch m.Method {
			case "Browser.getWindowForTarget":
				return reply{result: map[string]any{"windowId": 5, "bounds": map[string]any{"windowState": tc.state}}}, true
			case "Runtime.evaluate":
				if tc.fails {
					return reply{err: "Internal error"}, true
				}
				return evaluated(tc.visibility), true
			}
			return reply{}, false
		})
		_, tab := newTab(t, f)
		err := tab.Show(ctxT(t))
		if errors.Is(err, ErrHidden) != tc.hidden || (err != nil && !tc.hidden) != tc.fails {
			t.Errorf("%s/%s: Show %v, want hidden %v, failed %v", tc.state, tc.visibility, err, tc.hidden, tc.fails)
		}
		sb := f.calls("Browser.setWindowBounds")
		if restored := len(sb) == 1 && sb[0].Params["windowId"] == 5.0; restored != tc.restore {
			t.Errorf("%s/%s: restored %v, want %v (%+v)", tc.state, tc.visibility, restored, tc.restore, sb)
		}
		if n := len(f.calls("Page.bringToFront")) + len(f.calls("Target.activateTarget")); n != 0 {
			t.Errorf("%s/%s: brought the tab forward", tc.state, tc.visibility)
		}
	}
}

// Every session sets focus emulation, a tab attached again included: it lasts only as long as the
// session, and without it Chrome holds input for a tab that does not have the person's focus.
func TestEveryAttachEmulatesFocus(t *testing.T) {
	t.Parallel()
	f, _ := pageWorld(t)
	b := connect(t, f)
	tab, err := b.NewPage(ctxT(t))
	if err != nil {
		t.Fatal(err)
	}
	tab.Detach(ctxT(t))
	if _, err := b.Attach(ctxT(t), tab.TargetID); err != nil {
		t.Fatal(err)
	}
	fe := f.calls("Emulation.setFocusEmulationEnabled")
	if len(fe) != 2 || fe[0].SessionID != "ST1" || fe[1].SessionID != "ST1" || fe[0].Params["enabled"] != true {
		t.Errorf("focus emulation per session: %+v", fe)
	}
	for _, m := range f.methods() {
		if m == "Page.bringToFront" || m == "Browser.setWindowBounds" {
			t.Errorf("opening a page sent %s", m)
		}
	}
}

// Front is for the person's own step: it always brings the tab forward, restoring a minimised window.
func TestFrontRaisesForThePerson(t *testing.T) {
	t.Parallel()
	f := newFake(t, func(m fakeMsg) (reply, bool) {
		if m.Method == "Browser.getWindowForTarget" {
			return reply{result: map[string]any{"windowId": 7, "bounds": map[string]any{"windowState": "minimized"}}}, true
		}
		return reply{}, false
	})
	_, tab := newTab(t, f)
	if err := tab.Front(ctxT(t)); err != nil {
		t.Fatal(err)
	}
	if len(f.calls("Browser.setWindowBounds")) != 1 || len(f.calls("Page.bringToFront")) != 1 {
		t.Errorf("Front: %v", f.methods())
	}
	if len(f.calls("Runtime.evaluate")) != 0 {
		t.Error("Front need not ask whether the tab is visible")
	}
}

// Targets lists every target.
func TestTargets(t *testing.T) {
	t.Parallel()
	f := newFake(t, func(m fakeMsg) (reply, bool) {
		if m.Method != "Target.getTargets" {
			return reply{}, false
		}
		return reply{result: map[string]any{"targetInfos": []any{
			map[string]any{"targetId": "P1", "type": "page", "url": "https://a.example/"},
			map[string]any{"targetId": "W1", "type": "service_worker", "url": "https://a.example/sw.js"},
			map[string]any{"targetId": "P2", "type": "page", "url": "about:blank"},
		}}}, true
	})
	b := connect(t, f)
	ts, err := b.Targets(ctxT(t))
	if err != nil || len(ts) != 3 || ts[1] != (Target{ID: "W1", Type: "service_worker", URL: "https://a.example/sw.js"}) {
		t.Fatalf("Targets = %+v, %v", ts, err)
	}
	failing := connect(t, newFake(t, func(m fakeMsg) (reply, bool) { return reply{err: "no"}, m.Method == "Target.getTargets" }))
	if _, err := failing.Targets(ctxT(t)); err == nil {
		t.Error("Targets hid the browser's error")
	}
}

// When the browser cannot list its targets, a new page keeps to a window of its own.
func TestNewPageWhenTargetsFail(t *testing.T) {
	t.Parallel()
	f := newFake(t, refuse("Target.getTargets", "no"))
	b := connect(t, f)
	if _, err := b.NewPage(ctxT(t)); err != nil {
		t.Fatal(err)
	}
	if p := f.calls("Target.createTarget")[0].Params; p["newWindow"] != true {
		t.Errorf("create params %v", p)
	}
}

// Tab opens a new page for an empty id, attaches to a known one, and names a missing one as gone.
func TestTabByID(t *testing.T) {
	t.Parallel()
	f := newFake(t, func(m fakeMsg) (reply, bool) {
		if m.Method == "Target.attachToTarget" && m.Params["targetId"] == "T9" {
			return reply{err: "No target with given id found"}, true
		}
		return reply{}, false
	})
	b := connect(t, f)
	b.SetTiming(fast)
	tab, err := b.Tab(ctxT(t), "")
	if err != nil || tab.TargetID != "T1" || len(f.calls("Target.createTarget")) != 1 {
		t.Fatalf("new page: %v %v", err, f.methods())
	}
	if tab, err := b.Tab(ctxT(t), "T1"); err != nil || tab.Session != "S1" {
		t.Errorf("attach: %v", err)
	}
	if _, err := b.Tab(ctxT(t), "T9"); !errors.Is(err, ErrTabGone) {
		t.Errorf("missing tab: %v", err)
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

// frameOf is the tab's main frame as last recorded.
func frameOf(tab *Tab) string {
	tab.mu.Lock()
	defer tab.mu.Unlock()
	return string(tab.frame)
}

func TestNavigate(t *testing.T) {
	t.Parallel()
	f := newFake(t, nil)
	f.setHandle(func(m fakeMsg) (reply, bool) {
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
	})
	_, tab := newTab(t, f)
	// A stale load event from before the navigation must not end the wait early.
	tab.loaded <- struct{}{}
	if err := tab.Navigate(ctxT(t), "https://ok.test/"); err != nil {
		t.Fatal(err)
	}
	if fr := frameOf(tab); fr != "F9" {
		t.Errorf("frame %q", fr)
	}
	if err := tab.Navigate(ctxT(t), "https://bad.test/"); err == nil || !strings.Contains(err.Error(), "ERR_NAME_NOT_RESOLVED") {
		t.Errorf("navigation error: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Millisecond)
	defer cancel()
	if err := tab.Navigate(ctx, "https://slow.test/"); err != nil {
		t.Errorf("a committed page that never fires load is not an error: %v", err)
	}
	f.setHandle(refuse("Page.navigate", "Target closed"))
	if err := tab.Navigate(ctxT(t), "https://x.test/"); err == nil {
		t.Error("refused navigation must fail")
	}
}

// Navigate loads the page at the registry's rewrite of its URL, as every page does.
func TestNavigateLoadsThroughTheRewrite(t *testing.T) {
	t.Parallel()
	f := newFake(t, nil)
	f.setHandle(func(m fakeMsg) (reply, bool) {
		if m.Method != "Page.navigate" {
			return reply{}, false
		}
		return reply{result: map[string]any{"frameId": "F9"}, after: func() { f.event("S1", "Page.loadEventFired", map[string]any{}) }}, true
	})
	b := connectWith(t, f, NewTabs(func(u string) string { return "http://sandbox.test/proxy?u=" + u }))
	b.SetTiming(fast)
	tab, err := b.NewTab(ctxT(t), true)
	if err != nil {
		t.Fatal(err)
	}
	if err := tab.Navigate(ctxT(t), "https://example.com/a"); err != nil {
		t.Fatal(err)
	}
	if got := f.calls("Page.navigate")[0].Params["url"]; got != "http://sandbox.test/proxy?u=https://example.com/a" {
		t.Errorf("navigated to %v", got)
	}
}

// Open returns once the document can be read (DOMContentLoaded), without the load event.
func TestOpen(t *testing.T) {
	t.Parallel()
	f := newFake(t, nil)
	f.setHandle(func(m fakeMsg) (reply, bool) {
		if m.Method != "Page.navigate" {
			return reply{}, false
		}
		return reply{result: map[string]any{"frameId": "F9"}, after: func() { f.event("S1", "Page.domContentEventFired", map[string]any{}) }}, true
	})
	_, tab := newTab(t, f)
	tab.ready <- struct{}{} // left from an earlier document
	start := time.Now()
	if err := tab.Open(ctxT(t), "https://ok.test/"); err != nil {
		t.Fatal(err)
	}
	if d := time.Since(start); d > 2*time.Second {
		t.Errorf("Open waited %v without a load event", d)
	}
	if fr := frameOf(tab); fr != "F9" {
		t.Errorf("frame %q", fr)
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
	var mu sync.Mutex
	mode, evals := "", 0
	f := newFake(t, func(m fakeMsg) (reply, bool) {
		if m.Method != "Runtime.evaluate" {
			return reply{}, false
		}
		mu.Lock()
		defer mu.Unlock()
		evals++
		switch mode {
		case "exception":
			return reply{result: map[string]any{
				"result": map[string]any{"type": "object"},
				"exceptionDetails": map[string]any{
					"exceptionId": 1, "text": "Uncaught", "lineNumber": 0, "columnNumber": 0,
					"exception": map[string]any{"type": "object", "description": "ReferenceError: x is not defined"},
				},
			}}, true
		case "exception-text":
			return reply{result: map[string]any{
				"result":           map[string]any{"type": "object"},
				"exceptionDetails": map[string]any{"exceptionId": 1, "text": "Uncaught SyntaxError", "lineNumber": 0, "columnNumber": 0},
			}}, true
		case "stale-once":
			if evals == 1 {
				return reply{err: "Cannot find context with specified id"}, true
			}
		case "stale":
			return reply{err: "Cannot find context with specified id"}, true
		case "other":
			return reply{err: "Internal error"}, true
		case "odd":
			return evaluated("text"), true
		}
		return reply{}, false
	})
	_, tab := newTab(t, f)
	for _, c := range []struct {
		mode, want string
		evals      int
	}{
		{"exception", "script error: ReferenceError: x is not defined", 1},
		{"exception-text", "script error: Uncaught SyntaxError", 1},
		{"stale-once", "", 2},
		{"stale", "Cannot find context", 2},
		{"other", "Internal error", 1},
		{"odd", "", 1}, // the value is not the shape asked for: a decode error
	} {
		mu.Lock()
		mode, evals = c.mode, 0
		mu.Unlock()
		var out any
		if c.mode == "odd" {
			out = &struct{ N int }{}
		}
		err := tab.Eval(ctxT(t), "x", out)
		if c.mode == "odd" {
			if err == nil {
				t.Errorf("%s: decoded", c.mode)
			}
		} else if (c.want == "" && err != nil) || (c.want != "" && (err == nil || !strings.Contains(err.Error(), c.want))) {
			t.Errorf("%s: %v, want %q", c.mode, err, c.want)
		}
		mu.Lock()
		n := evals
		mu.Unlock()
		if n != c.evals {
			t.Errorf("%s: %d evaluations, want %d", c.mode, n, c.evals)
		}
	}
	if n := len(f.calls("Page.createIsolatedWorld")); n != 3 {
		t.Errorf("a stale context makes a new world: %d worlds", n)
	}

	f.setHandle(refuse("Page.getFrameTree", "no frame"))
	tab.mu.Lock()
	tab.world, tab.frame = 0, ""
	tab.mu.Unlock()
	if err := tab.Eval(ctxT(t), "x", nil); err == nil || !strings.Contains(err.Error(), "no frame") {
		t.Errorf("frame tree error: %v", err)
	}
	f.setHandle(refuse("Page.createIsolatedWorld", "no world"))
	if err := tab.Eval(ctxT(t), "x", nil); err == nil || !strings.Contains(err.Error(), "no world") {
		t.Errorf("world error: %v", err)
	}
}

func TestSetFiles(t *testing.T) {
	t.Parallel()
	var object atomic.Value
	object.Store("O1")
	f := newFake(t, func(m fakeMsg) (reply, bool) {
		if m.Method == "Runtime.evaluate" {
			r := map[string]any{"type": "object"}
			if o := object.Load().(string); o != "" {
				r["objectId"] = o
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
	object.Store("")
	if err := tab.SetFiles(ctxT(t), "null", []string{"x"}); err == nil || err.Error() != "file input not found" {
		t.Errorf("missing input: %v", err)
	}
	f.setHandle(refuse("Runtime.evaluate", "Internal error"))
	if err := tab.SetFiles(ctxT(t), "x", []string{"x"}); err == nil || !strings.Contains(err.Error(), "Internal error") {
		t.Errorf("evaluation error: %v", err)
	}
	f.setHandle(refuse("Page.createIsolatedWorld", "no world"))
	tab.mu.Lock()
	tab.world = 0
	tab.mu.Unlock()
	if err := tab.SetFiles(ctxT(t), "x", []string{"x"}); err == nil || !strings.Contains(err.Error(), "no world") {
		t.Errorf("world error: %v", err)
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

// Back steps to the previous history entry and waits for the page; with nothing to go back to, or a
// browser that refuses, it fails.
func TestBack(t *testing.T) {
	t.Parallel()
	history := func(current int, ids ...int) reply {
		var entries []any
		for _, id := range ids {
			entries = append(entries, map[string]any{"id": id})
		}
		return reply{result: map[string]any{"currentIndex": current, "entries": entries}}
	}
	for _, c := range []struct {
		name    string
		history reply
		refuse  string
		want    string
		entry   any // the entry navigated to, nil for none
	}{
		{"one step back", history(1, 5, 6), "", "", 5.0},
		{"first page", history(0, 5), "", "no page to go back to", nil},
		{"index past the entries", history(2, 5, 6), "", "no page to go back to", nil},
		{"history refused", reply{err: "no history"}, "", "no history", nil},
		{"step refused", history(1, 5, 6), "Page.navigateToHistoryEntry", "refused", 5.0},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			f := newFake(t, func(m fakeMsg) (reply, bool) {
				switch m.Method {
				case "Page.getNavigationHistory":
					return c.history, true
				case c.refuse:
					return reply{err: "refused"}, true
				}
				return reply{}, false
			})
			_, tab := newTab(t, f)
			err := tab.Back(ctxT(t))
			if c.want == "" && err != nil || c.want != "" && (err == nil || !strings.Contains(err.Error(), c.want)) {
				t.Errorf("%v, want %q", err, c.want)
			}
			var entry any
			if nav := f.calls("Page.navigateToHistoryEntry"); len(nav) == 1 {
				entry = nav[0].Params["entryId"]
			}
			if entry != c.entry {
				t.Errorf("went to entry %v, want %v", entry, c.entry)
			}
			if settled := len(f.calls("Runtime.evaluate")) > 0; settled != (c.want == "") {
				t.Errorf("waited for the page: %v", settled)
			}
		})
	}
}

// Against a real Chrome: Open returns once the document can be read, without waiting for a resource
// that holds load back; Navigate waits for load.
func TestOpenDoesNotWaitForLoad(t *testing.T) {
	t.Parallel()
	_, tab, ctx := chromeTab(t)
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/slow.png" {
			select { // an ad or tracker that answers late
			case <-release:
			case <-r.Context().Done():
			}
			return
		}
		fmt.Fprint(w, `<title>t</title><h1 id=h>ready</h1><img src="/slow.png">`)
	}))
	defer srv.Close()
	defer close(release)
	start := time.Now()
	if err := tab.Open(ctx, srv.URL+"/"); err != nil {
		t.Fatal(err)
	}
	if d := time.Since(start); d > 5*time.Second {
		t.Errorf("Open waited %v for a page whose load never fires", d)
	}
	var h string
	if err := tab.Eval(ctx, `document.getElementById('h').textContent`, &h); err != nil || h != "ready" {
		t.Errorf("document not readable after Open: %q %v", h, err)
	}
	nctx, ncancel := context.WithTimeout(ctx, 1500*time.Millisecond)
	defer ncancel()
	start = time.Now()
	tab.Navigate(nctx, srv.URL+"/again")
	if d := time.Since(start); d < time.Second {
		t.Errorf("Navigate returned after %v: the slow resource did not hold load back, so this test proves nothing", d)
	}
}
