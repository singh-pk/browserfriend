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
	fake := newFake(t, nil)

	browser, tab := newTab(t, fake)
	if tab.TargetID != "T1" || tab.Session != "S1" {
		t.Fatalf("tab %s/%s", tab.TargetID, tab.Session)
	}

	create := fake.calls("Target.createTarget")[0]

	attach := fake.calls("Target.attachToTarget")[0]
	if create.Params["background"] != true || create.Params["url"] != "about:blank" || attach.Params["targetId"] != "T1" || attach.Params["flatten"] != true {
		t.Errorf("create %+v attach %+v", create.Params, attach.Params)
	}

	if enables := fake.calls("Page.enable"); len(enables) != 1 || enables[0].SessionID != "S1" {
		t.Errorf("Page.enable %+v", enables)
	}

	for _, method := range fake.methods() {
		if strings.HasPrefix(method, "Runtime.enable") || strings.HasPrefix(method, "Log.") || strings.HasPrefix(method, "Console.") {
			t.Errorf("sent %s: pages can detect it", method)
		}
	}

	if x, y := tab.Pointer(); x != 200 || y != 200 {
		t.Errorf("start pointer %v,%v", x, y)
	}

	if err := tab.Detach(testContext(t)); err != nil {
		t.Fatal(err)
	}

	if detaches := fake.calls("Target.detachFromTarget"); len(detaches) != 1 || detaches[0].Params["sessionId"] != "S1" {
		t.Errorf("detach %+v", detaches)
	}

	browser.mutex.Lock()
	routed := len(browser.tabs)
	browser.mutex.Unlock()

	if routed != 0 {
		t.Error("detached tab still routed")
	}

	again, err := browser.Attach(testContext(t), "T1")
	if err != nil || again.Session != "S1" {
		t.Fatalf("attach again: %v", err)
	}

	if err := again.Close(testContext(t)); err != nil || fake.calls("Target.closeTarget")[0].Params["targetId"] != "T1" {
		t.Errorf("close: %v %v", err, fake.calls("Target.closeTarget"))
	}
}

func TestNewWindow(t *testing.T) {
	t.Parallel()
	fake := newFake(t, nil)

	browser := connect(t, fake)
	if _, err := browser.NewWindow(testContext(t)); err != nil {
		t.Fatal(err)
	}

	if params := fake.calls("Target.createTarget")[0].Params; params["newWindow"] != true || params["background"] != nil {
		t.Errorf("create params %v", params)
	}
}

// A tab that fails to open is cleaned up: closed when it cannot be attached, detached when it cannot be
// set up, and forgotten by the registry either way.
func TestNewTabFailuresCleanUp(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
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
			fake := newFake(t, refuse(test.failing, "nope"))
			browser := connect(t, fake)

			var err error
			if window {
				_, err = browser.NewWindow(testContext(t))
			} else {
				_, err = browser.NewTab(testContext(t), false)
			}

			if err == nil || !strings.Contains(err.Error(), "nope") {
				t.Errorf("%s (window %v): %v", test.name, window, err)
			}

			if test.cleanup != "" && len(fake.calls(test.cleanup)) != 1 {
				t.Errorf("%s (window %v): no %s after the failure: %v", test.name, window, test.cleanup, fake.methods())
			}

			if test.failing == "Target.attachToTarget" {
				if got := browser.opened.take(browser.address); len(got) != 0 {
					t.Errorf("%s (window %v): still recorded %v", test.name, window, got)
				}
			}
		}
	}
}

// A page opens as a tab in the current window, a second one in use gets a window of its own, and none
// takes the person's focus.
func TestNewPageUsesCurrentWindowUnlessBusy(t *testing.T) {
	t.Parallel()
	fake, gone := pageWorld(t)
	browser := connect(t, fake)
	created := func(i int) map[string]any { return fake.calls("Target.createTarget")[i].Params }

	first, err := browser.NewPage(testContext(t))
	if err != nil {
		t.Fatal(err)
	}

	if params := created(0); params["newWindow"] != nil || params["background"] != false || params["focus"] != false {
		t.Errorf("first page should be a tab in the current window without focus: %v", params)
	}

	if _, err := browser.NewPage(testContext(t)); err != nil {
		t.Fatal(err)
	}

	if params := created(1); params["newWindow"] != true || params["focus"] != false {
		t.Errorf("second page in use should get its own window without focus: %v", params)
	}

	// Closing both frees the current window again; so does the person closing a tab by hand.
	first.Close(testContext(t))
	gone("T2")

	third, err := browser.NewPage(testContext(t))
	if err != nil {
		t.Fatal(err)
	}

	if params := created(2); params["newWindow"] != nil || params["focus"] != false {
		t.Errorf("with nothing in use the page should be a tab again: %v", params)
	}

	if _, err := browser.NewWindow(testContext(t)); err != nil {
		t.Fatal(err)
	}

	if params := created(3); params["newWindow"] != true || params["focus"] != false {
		t.Errorf("NewWindow must not take focus: %v", params)
	}

	third.Close(testContext(t))

	// Background tabs (reading, printing) never count as in use.
	if _, err := browser.NewTab(testContext(t), true); err != nil {
		t.Fatal(err)
	}

	if params := created(4); params["focus"] != nil {
		t.Errorf("a background tab takes no focus option: %v", params)
	}

	// T4, the window opened above, is still in use, so the next page gets a window; once it closes, a tab.
	if _, err := browser.NewPage(testContext(t)); err != nil {
		t.Fatal(err)
	}

	if params := created(5); params["newWindow"] != true {
		t.Errorf("the open window T4 is in use (the background tab is not): %v", params)
	}

	gone("T4")
	gone("T6")

	if _, err := browser.NewPage(testContext(t)); err != nil {
		t.Fatal(err)
	}

	if params := created(6); params["newWindow"] != nil {
		t.Errorf("only a background tab is open, so the page should be a tab: %v", params)
	}
}

// Show restores a minimised window in place and never brings a tab forward: a tab hidden behind
// another tab of its window is reported, not raised over the person's work.
func TestShowNeverTakesFocus(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		state, visibility string
		restore, hidden   bool
		fails             bool
	}{
		{"normal", "visible", false, false, false},
		{"minimized", "visible", true, false, false},
		{"normal", "hidden", false, true, false},
		{"normal", "unreadable", false, false, true},
	} {
		fake := newFake(t, func(message fakeMessage) (reply, bool) {
			switch message.Method {
			case "Browser.getWindowForTarget":
				return reply{result: map[string]any{"windowId": 5, "bounds": map[string]any{"windowState": test.state}}}, true
			case "Runtime.evaluate":
				if test.fails {
					return reply{err: "Internal error"}, true
				}

				return evaluated(test.visibility), true
			}

			return reply{}, false
		})

		_, tab := newTab(t, fake)

		err := tab.Show(testContext(t))
		if errors.Is(err, ErrHidden) != test.hidden || (err != nil && !test.hidden) != test.fails {
			t.Errorf("%s/%s: Show %v, want hidden %v, failed %v", test.state, test.visibility, err, test.hidden, test.fails)
		}

		setBounds := fake.calls("Browser.setWindowBounds")
		if restored := len(setBounds) == 1 && setBounds[0].Params["windowId"] == 5.0; restored != test.restore {
			t.Errorf("%s/%s: restored %v, want %v (%+v)", test.state, test.visibility, restored, test.restore, setBounds)
		}

		if count := len(fake.calls("Page.bringToFront")) + len(fake.calls("Target.activateTarget")); count != 0 {
			t.Errorf("%s/%s: brought the tab forward", test.state, test.visibility)
		}
	}
}

// Every session sets focus emulation, a tab attached again included: it lasts only as long as the
// session, and without it Chrome holds input for a tab that does not have the person's focus.
func TestEveryAttachEmulatesFocus(t *testing.T) {
	t.Parallel()
	fake, _ := pageWorld(t)
	browser := connect(t, fake)

	tab, err := browser.NewPage(testContext(t))
	if err != nil {
		t.Fatal(err)
	}

	tab.Detach(testContext(t))

	if _, err := browser.Attach(testContext(t), tab.TargetID); err != nil {
		t.Fatal(err)
	}

	focus := fake.calls("Emulation.setFocusEmulationEnabled")
	if len(focus) != 2 || focus[0].SessionID != "ST1" || focus[1].SessionID != "ST1" || focus[0].Params["enabled"] != true {
		t.Errorf("focus emulation per session: %+v", focus)
	}

	for _, method := range fake.methods() {
		if method == "Page.bringToFront" || method == "Browser.setWindowBounds" {
			t.Errorf("opening a page sent %s", method)
		}
	}
}

// Front is for the person's own step: it always brings the tab forward, restoring a minimised window.
func TestFrontRaisesForThePerson(t *testing.T) {
	t.Parallel()
	fake := newFake(t, func(message fakeMessage) (reply, bool) {
		if message.Method == "Browser.getWindowForTarget" {
			return reply{result: map[string]any{"windowId": 7, "bounds": map[string]any{"windowState": "minimized"}}}, true
		}

		return reply{}, false
	})

	_, tab := newTab(t, fake)
	if err := tab.Front(testContext(t)); err != nil {
		t.Fatal(err)
	}

	if len(fake.calls("Browser.setWindowBounds")) != 1 || len(fake.calls("Page.bringToFront")) != 1 {
		t.Errorf("Front: %v", fake.methods())
	}

	if len(fake.calls("Runtime.evaluate")) != 0 {
		t.Error("Front need not ask whether the tab is visible")
	}
}

// Targets lists every target.
func TestTargets(t *testing.T) {
	t.Parallel()
	fake := newFake(t, func(message fakeMessage) (reply, bool) {
		if message.Method != "Target.getTargets" {
			return reply{}, false
		}

		return reply{result: map[string]any{"targetInfos": []any{
			map[string]any{"targetId": "P1", "type": "page", "url": "https://a.example/"},
			map[string]any{"targetId": "W1", "type": "service_worker", "url": "https://a.example/sw.js"},
			map[string]any{"targetId": "P2", "type": "page", "url": "about:blank"},
		}}}, true
	})

	browser := connect(t, fake)

	targets, err := browser.Targets(testContext(t))
	if err != nil || len(targets) != 3 || targets[1] != (Target{ID: "W1", Type: "service_worker", URL: "https://a.example/sw.js"}) {
		t.Fatalf("Targets = %+v, %v", targets, err)
	}

	failing := connect(t, newFake(t, func(message fakeMessage) (reply, bool) {
		return reply{err: "no"}, message.Method == "Target.getTargets"
	}))

	if _, err := failing.Targets(testContext(t)); err == nil {
		t.Error("Targets hid the browser's error")
	}
}

// When the browser cannot list its targets, a new page keeps to a window of its own.
func TestNewPageWhenTargetsFail(t *testing.T) {
	t.Parallel()
	fake := newFake(t, refuse("Target.getTargets", "no"))

	browser := connect(t, fake)
	if _, err := browser.NewPage(testContext(t)); err != nil {
		t.Fatal(err)
	}

	if params := fake.calls("Target.createTarget")[0].Params; params["newWindow"] != true {
		t.Errorf("create params %v", params)
	}
}

// Tab opens a new page for an empty id, attaches to a known one, and names a missing one as gone.
func TestTabByID(t *testing.T) {
	t.Parallel()
	fake := newFake(t, func(message fakeMessage) (reply, bool) {
		if message.Method == "Target.attachToTarget" && message.Params["targetId"] == "T9" {
			return reply{err: "No target with given id found"}, true
		}

		return reply{}, false
	})

	browser := connect(t, fake)
	browser.SetTiming(fast)

	tab, err := browser.Tab(testContext(t), "")
	if err != nil || tab.TargetID != "T1" || len(fake.calls("Target.createTarget")) != 1 {
		t.Fatalf("new page: %v %v", err, fake.methods())
	}

	if tab, err := browser.Tab(testContext(t), "T1"); err != nil || tab.Session != "S1" {
		t.Errorf("attach: %v", err)
	}

	if _, err := browser.Tab(testContext(t), "T9"); !errors.Is(err, ErrTabGone) {
		t.Errorf("missing tab: %v", err)
	}
}

func TestEventsReachOnlyTheirTab(t *testing.T) {
	t.Parallel()
	fake := newFake(t, nil)
	_, tab := newTab(t, fake)
	got := make(chan string, 10)

	tab.On(func(method string, params jsonv2.Value) {
		var decoded struct {
			N int `json:"n"`
		}
		Decode(params, &decoded)

		got <- fmt.Sprintf("%s:%d", method, decoded.N)
	})

	fake.event("OTHER", "Test.event", map[string]any{"n": 1})
	fake.event("", "Test.event", map[string]any{"n": 2})
	fake.event("S1", "Test.event", map[string]any{"n": 3})

	select {
	case delivered := <-got:
		if delivered != "Test.event:3" {
			t.Errorf("first event to reach the tab: %s", delivered)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("event not delivered")
	}

	select {
	case delivered := <-got:
		t.Errorf("unexpected event %s", delivered)
	case <-time.After(30 * time.Millisecond):
	}
}

func TestDialogsAreAnswered(t *testing.T) {
	t.Parallel()
	fake := newFake(t, nil)
	_, tab := newTab(t, fake)
	fake.event("S1", "Page.javascriptDialogOpening", map[string]any{"type": "confirm", "message": "Leave site?"})
	fake.event("S1", "Page.javascriptDialogOpening", map[string]any{"type": "alert", "message": "Saved"})
	handled := fake.waitFor("Page.handleJavaScriptDialog", 2)

	accepted := map[any]int{}
	for _, message := range handled {
		accepted[message.Params["accept"]]++
		if message.SessionID != "S1" {
			t.Errorf("answered on session %q", message.SessionID)
		}
	}

	if accepted[true] != 1 || accepted[false] != 1 {
		t.Errorf("an alert is accepted and a confirm declined: %v", accepted)
	}

	if dialogs := tab.Dialogs(); strings.Join(dialogs, "|") != "confirm: Leave site?|alert: Saved" {
		t.Errorf("dialogs %q", dialogs)
	}

	if dialogs := tab.Dialogs(); dialogs != nil {
		t.Errorf("Dialogs must clear: %q", dialogs)
	}
}

// frameOf is the tab's main frame as last recorded.
func frameOf(tab *Tab) string {
	tab.mutex.Lock()
	defer tab.mutex.Unlock()

	return string(tab.frame)
}

func TestNavigate(t *testing.T) {
	t.Parallel()
	fake := newFake(t, nil)
	fake.setHandle(func(message fakeMessage) (reply, bool) {
		if message.Method != "Page.navigate" {
			return reply{}, false
		}

		switch message.Params["url"] {
		case "https://bad.test/":
			return reply{result: map[string]any{"frameId": "F2", "errorText": "net::ERR_NAME_NOT_RESOLVED"}}, true
		case "https://slow.test/":
			return reply{result: map[string]any{"frameId": "F3"}}, true // never loads
		}

		return reply{result: map[string]any{"frameId": "F9"}, after: func() { fake.event("S1", "Page.loadEventFired", map[string]any{}) }}, true
	})

	_, tab := newTab(t, fake)
	// A stale load event from before the navigation must not end the wait early.
	tab.loaded <- struct{}{}

	if err := tab.Navigate(testContext(t), "https://ok.test/"); err != nil {
		t.Fatal(err)
	}

	if frame := frameOf(tab); frame != "F9" {
		t.Errorf("frame %q", frame)
	}

	if err := tab.Navigate(testContext(t), "https://bad.test/"); err == nil || !strings.Contains(err.Error(), "ERR_NAME_NOT_RESOLVED") {
		t.Errorf("navigation error: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Millisecond)
	defer cancel()

	if err := tab.Navigate(ctx, "https://slow.test/"); err != nil {
		t.Errorf("a committed page that never fires load is not an error: %v", err)
	}

	fake.setHandle(refuse("Page.navigate", "Target closed"))

	if err := tab.Navigate(testContext(t), "https://x.test/"); err == nil {
		t.Error("refused navigation must fail")
	}
}

// Navigate loads the page at the registry's rewrite of its URL, as every page does.
func TestNavigateLoadsThroughTheRewrite(t *testing.T) {
	t.Parallel()
	fake := newFake(t, nil)
	fake.setHandle(func(message fakeMessage) (reply, bool) {
		if message.Method != "Page.navigate" {
			return reply{}, false
		}

		return reply{result: map[string]any{"frameId": "F9"}, after: func() { fake.event("S1", "Page.loadEventFired", map[string]any{}) }}, true
	})

	browser := connectWith(t, fake, NewTabs(func(pageURL string) string { return "http://sandbox.test/proxy?u=" + pageURL }))
	browser.SetTiming(fast)

	tab, err := browser.NewTab(testContext(t), true)
	if err != nil {
		t.Fatal(err)
	}

	if err := tab.Navigate(testContext(t), "https://example.com/a"); err != nil {
		t.Fatal(err)
	}

	if got := fake.calls("Page.navigate")[0].Params["url"]; got != "http://sandbox.test/proxy?u=https://example.com/a" {
		t.Errorf("navigated to %v", got)
	}
}

// Open returns once the document can be read (DOMContentLoaded), without the load event.
func TestOpen(t *testing.T) {
	t.Parallel()
	fake := newFake(t, nil)
	fake.setHandle(func(message fakeMessage) (reply, bool) {
		if message.Method != "Page.navigate" {
			return reply{}, false
		}

		return reply{result: map[string]any{"frameId": "F9"}, after: func() { fake.event("S1", "Page.domContentEventFired", map[string]any{}) }}, true
	})

	_, tab := newTab(t, fake)
	tab.ready <- struct{}{} // left from an earlier document

	start := time.Now()

	if err := tab.Open(testContext(t), "https://ok.test/"); err != nil {
		t.Fatal(err)
	}

	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Errorf("Open waited %v without a load event", elapsed)
	}

	if frame := frameOf(tab); frame != "F9" {
		t.Errorf("frame %q", frame)
	}
}

func TestEvalUsesOneIsolatedWorld(t *testing.T) {
	t.Parallel()
	fake := newFake(t, func(message fakeMessage) (reply, bool) {
		if message.Method == "Runtime.evaluate" {
			if message.Params["contextId"] != 7.0 || message.Params["returnByValue"] != true || message.Params["awaitPromise"] != true {
				return reply{err: fmt.Sprintf("bad params %v", message.Params)}, true
			}

			return reply{result: map[string]any{"result": map[string]any{"type": "object", "value": []any{"a", 1}}}}, true
		}

		return reply{}, false
	})

	_, tab := newTab(t, fake)

	var out []any
	if err := tab.Eval(testContext(t), "[1]", &out); err != nil || fmt.Sprint(out) != "[a 1]" {
		t.Fatalf("eval: %v %v", err, out)
	}

	if err := tab.Eval(testContext(t), "1", nil); err != nil {
		t.Fatal(err)
	}

	worlds := fake.calls("Page.createIsolatedWorld")
	if len(worlds) != 1 || len(fake.calls("Page.getFrameTree")) != 1 || worlds[0].Params["frameId"] != "F1" || worlds[0].Params["worldName"] != tab.worldName() {
		t.Fatalf("world made once per document: %v", worlds)
	}

	if strings.Contains(tab.worldName(), string(tab.TargetID)) || len(tab.worldName()) != 13 {
		t.Errorf("world name %q leaks the target id or has an odd shape", tab.worldName())
	}

	// A new top-level document drops the world; a subframe navigation does not.
	fake.event("S1", "Page.frameNavigated", map[string]any{"frame": map[string]any{"id": "SUB", "parentId": "F1", "loaderId": "L", "url": "x", "securityOrigin": "x", "mimeType": "text/html"}})
	fake.event("S1", "Page.frameNavigated", map[string]any{"frame": map[string]any{"id": "F2", "loaderId": "L", "url": "x", "securityOrigin": "x", "mimeType": "text/html"}})

	deadline := time.Now().Add(2 * time.Second)

	for {
		tab.mutex.Lock()
		world, frame := tab.world, tab.frame
		tab.mutex.Unlock()

		if world == 0 && frame == "F2" {
			break
		}

		if time.Now().After(deadline) {
			t.Fatalf("world %d frame %q after navigation", world, frame)
		}

		time.Sleep(5 * time.Millisecond)
	}

	if err := tab.Eval(testContext(t), "1", nil); err != nil {
		t.Fatal(err)
	}

	worlds = fake.calls("Page.createIsolatedWorld")
	if len(worlds) != 2 || worlds[1].Params["frameId"] != "F2" || len(fake.calls("Page.getFrameTree")) != 1 {
		t.Errorf("new world in the new frame: %v", worlds)
	}
}

func TestEvalErrors(t *testing.T) {
	t.Parallel()

	var mutex sync.Mutex

	mode, evaluations := "", 0
	fake := newFake(t, func(message fakeMessage) (reply, bool) {
		if message.Method != "Runtime.evaluate" {
			return reply{}, false
		}

		mutex.Lock()
		defer mutex.Unlock()

		evaluations++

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
			if evaluations == 1 {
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

	_, tab := newTab(t, fake)

	for _, test := range []struct {
		mode, want  string
		evaluations int
	}{
		{"exception", "script error: ReferenceError: x is not defined", 1},
		{"exception-text", "script error: Uncaught SyntaxError", 1},
		{"stale-once", "", 2},
		{"stale", "Cannot find context", 2},
		{"other", "Internal error", 1},
		{"odd", "", 1}, // the value is not the shape asked for: a decode error
	} {
		mutex.Lock()
		mode, evaluations = test.mode, 0
		mutex.Unlock()

		var out any
		if test.mode == "odd" {
			out = &struct{ N int }{}
		}

		err := tab.Eval(testContext(t), "x", out)
		if test.mode == "odd" {
			if err == nil {
				t.Errorf("%s: decoded", test.mode)
			}
		} else if (test.want == "" && err != nil) || (test.want != "" && (err == nil || !strings.Contains(err.Error(), test.want))) {
			t.Errorf("%s: %v, want %q", test.mode, err, test.want)
		}

		mutex.Lock()
		evaluations := evaluations
		mutex.Unlock()

		if evaluations != test.evaluations {
			t.Errorf("%s: %d evaluations, want %d", test.mode, evaluations, test.evaluations)
		}
	}

	if count := len(fake.calls("Page.createIsolatedWorld")); count != 3 {
		t.Errorf("a stale context makes a new world: %d worlds", count)
	}

	fake.setHandle(refuse("Page.getFrameTree", "no frame"))
	tab.mutex.Lock()
	tab.world, tab.frame = 0, ""
	tab.mutex.Unlock()

	if err := tab.Eval(testContext(t), "x", nil); err == nil || !strings.Contains(err.Error(), "no frame") {
		t.Errorf("frame tree error: %v", err)
	}

	fake.setHandle(refuse("Page.createIsolatedWorld", "no world"))

	if err := tab.Eval(testContext(t), "x", nil); err == nil || !strings.Contains(err.Error(), "no world") {
		t.Errorf("world error: %v", err)
	}
}

func TestSetFiles(t *testing.T) {
	t.Parallel()

	var object atomic.Value
	object.Store("O1")

	fake := newFake(t, func(message fakeMessage) (reply, bool) {
		if message.Method == "Runtime.evaluate" {
			remoteObject := map[string]any{"type": "object"}
			if objectID := object.Load().(string); objectID != "" {
				remoteObject["objectId"] = objectID
			}

			return reply{result: map[string]any{"result": remoteObject}}, true
		}

		return reply{}, false
	})

	_, tab := newTab(t, fake)
	if err := tab.SetFiles(testContext(t), "document.querySelector('input[type=file]')", []string{"/tmp/cv.pdf"}); err != nil {
		t.Fatal(err)
	}

	setFiles := fake.calls("DOM.setFileInputFiles")
	if len(setFiles) != 1 || setFiles[0].Params["objectId"] != "O1" || fmt.Sprint(setFiles[0].Params["files"]) != "[/tmp/cv.pdf]" {
		t.Errorf("setFileInputFiles %+v", setFiles)
	}

	if releases := fake.calls("Runtime.releaseObject"); len(releases) != 1 || releases[0].Params["objectId"] != "O1" {
		t.Errorf("object not released: %+v", releases)
	}

	evaluate := fake.calls("Runtime.evaluate")[0]
	if evaluate.Params["returnByValue"] != nil {
		t.Error("SetFiles needs the object, not its value")
	}

	object.Store("")

	if err := tab.SetFiles(testContext(t), "null", []string{"x"}); err == nil || err.Error() != "file input not found" {
		t.Errorf("missing input: %v", err)
	}

	fake.setHandle(refuse("Runtime.evaluate", "Internal error"))

	if err := tab.SetFiles(testContext(t), "x", []string{"x"}); err == nil || !strings.Contains(err.Error(), "Internal error") {
		t.Errorf("evaluation error: %v", err)
	}

	fake.setHandle(refuse("Page.createIsolatedWorld", "no world"))
	tab.mutex.Lock()
	tab.world = 0
	tab.mutex.Unlock()

	if err := tab.SetFiles(testContext(t), "x", []string{"x"}); err == nil || !strings.Contains(err.Error(), "no world") {
		t.Errorf("world error: %v", err)
	}
}

func TestRandomName(t *testing.T) {
	t.Parallel()

	first, second := randomName(), randomName()
	if first == second || len(first) != 13 || first[0] != 'w' {
		t.Errorf("names %q %q", first, second)
	}

	firstTab, secondTab := &Tab{TargetID: "A"}, &Tab{TargetID: "B"}
	if firstTab.worldName() == secondTab.worldName() || firstTab.worldName() != (&Tab{TargetID: "A"}).worldName() {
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

	for _, test := range []struct {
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
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			fake := newFake(t, func(message fakeMessage) (reply, bool) {
				switch message.Method {
				case "Page.getNavigationHistory":
					return test.history, true
				case test.refuse:
					return reply{err: "refused"}, true
				}

				return reply{}, false
			})

			_, tab := newTab(t, fake)

			err := tab.Back(testContext(t))
			if test.want == "" && err != nil || test.want != "" && (err == nil || !strings.Contains(err.Error(), test.want)) {
				t.Errorf("%v, want %q", err, test.want)
			}

			var entry any
			if navigations := fake.calls("Page.navigateToHistoryEntry"); len(navigations) == 1 {
				entry = navigations[0].Params["entryId"]
			}

			if entry != test.entry {
				t.Errorf("went to entry %v, want %v", entry, test.entry)
			}

			if settled := len(fake.calls("Runtime.evaluate")) > 0; settled != (test.want == "") {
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
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.URL.Path == "/slow.png" {
			select { // an ad or tracker that answers late
			case <-release:
			case <-request.Context().Done():
			}

			return
		}

		fmt.Fprint(writer, `<title>t</title><h1 id=h>ready</h1><img src="/slow.png">`)
	}))

	defer server.Close()
	defer close(release)

	start := time.Now()

	if err := tab.Open(ctx, server.URL+"/"); err != nil {
		t.Fatal(err)
	}

	if elapsed := time.Since(start); elapsed > 5*time.Second {
		t.Errorf("Open waited %v for a page whose load never fires", elapsed)
	}

	var heading string
	if err := tab.Eval(ctx, `document.getElementById('h').textContent`, &heading); err != nil || heading != "ready" {
		t.Errorf("document not readable after Open: %q %v", heading, err)
	}

	navigateCtx, cancelNavigate := context.WithTimeout(ctx, 1500*time.Millisecond)
	defer cancelNavigate()

	start = time.Now()

	tab.Navigate(navigateCtx, server.URL+"/again")

	if elapsed := time.Since(start); elapsed < time.Second {
		t.Errorf("Navigate returned after %v: the slow resource did not hold load back, so this test proves nothing", elapsed)
	}
}
