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
)

func TestNewTabAttachesWithoutRuntime(t *testing.T) {
	t.Parallel()
	fake := newFake(t, nil)

	browser, tab := newTab(t, fake)
	if tab.TargetID != "T1" || tab.session != "S1" {
		t.Fatalf("tab %s/%s", tab.TargetID, tab.session)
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

	tab.SetPointer(640, 90)

	if x, y := tab.Pointer(); x != 640 || y != 90 {
		t.Errorf("pointer after SetPointer %v,%v", x, y)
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
	if err != nil || again.session != "S1" {
		t.Fatalf("attach again: %v", err)
	}

	if err := again.Close(testContext(t)); err != nil || fake.calls("Target.closeTarget")[0].Params["targetId"] != "T1" {
		t.Errorf("close: %v %v", err, fake.calls("Target.closeTarget"))
	}
}

// A tab that cannot be attached to is ErrTabGone, with the browser's reason kept.
func TestAttachToAGoneTab(t *testing.T) {
	t.Parallel()
	browser := connect(t, newFake(t, refuse("Target.attachToTarget", "No target with given id found")))

	_, err := browser.Attach(testContext(t), "T9")
	if !errors.Is(err, ErrTabGone) || err.Error() != "is gone (closed?): Target.attachToTarget: No target with given id found (-32000)" {
		t.Errorf("attach to a gone tab: %v", err)
	}
}

// A tab in the current window, a window of its own and a background tab: none takes the person's focus.
func TestNewTabsTakeNoFocus(t *testing.T) {
	t.Parallel()
	fake := newFake(t, nil)
	browser := connect(t, fake)
	created := func(i int) map[string]any { return fake.calls("Target.createTarget")[i].Params }

	if _, err := browser.NewTab(testContext(t), false); err != nil {
		t.Fatal(err)
	}

	if params := created(0); params["newWindow"] != nil || params["background"] != false || params["focus"] != false {
		t.Errorf("a tab in the current window without focus: %v", params)
	}

	if _, err := browser.NewWindow(testContext(t)); err != nil {
		t.Fatal(err)
	}

	if params := created(1); params["newWindow"] != true || params["background"] != nil || params["focus"] != false {
		t.Errorf("a window of its own without focus: %v", params)
	}

	if _, err := browser.NewTab(testContext(t), true); err != nil {
		t.Fatal(err)
	}

	if params := created(2); params["background"] != true || params["focus"] != nil {
		t.Errorf("a background tab takes no focus option: %v", params)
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

// show restores a minimised window in place and never brings a tab forward: a tab hidden behind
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

		err := tab.show(testContext(t))
		if errors.Is(err, errHidden) != test.hidden || (err != nil && !test.hidden) != test.fails {
			t.Errorf("%s/%s: show %v, want hidden %v, failed %v", test.state, test.visibility, err, test.hidden, test.fails)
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
	fake := pageWorld(t)
	browser := connect(t, fake)

	tab, err := browser.NewTab(testContext(t), false)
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

func TestEventsReachOnlyTheirTab(t *testing.T) {
	t.Parallel()
	fake := newFake(t, nil)
	_, tab := newTab(t, fake)

	for _, session := range []string{"OTHER", "", "S1"} {
		fake.event(session, "Page.javascriptDialogOpening", map[string]any{"type": "alert", "message": session})
	}

	fake.waitFor("Page.handleJavaScriptDialog", 1)

	if dialogs := tab.Dialogs(); strings.Join(dialogs, "|") != "alert: S1" || len(fake.calls("Page.handleJavaScriptDialog")) != 1 {
		t.Errorf("dialogs %q", dialogs)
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

// Open returns once the document can be read (DOMContentLoaded), without the load event and not on a
// signal left from an earlier document. A committed page that never gets there is not an error.
func TestOpen(t *testing.T) {
	t.Parallel()
	fake := newFake(t, nil)
	fake.setHandle(func(message fakeMessage) (reply, bool) {
		if message.Method != "Page.navigate" {
			return reply{}, false
		}

		switch message.Params["url"] {
		case "https://bad.test/":
			return reply{result: map[string]any{"frameId": "T1", "errorText": "net::ERR_NAME_NOT_RESOLVED"}}, true
		case "https://slow.test/":
			return reply{result: map[string]any{"frameId": "T1"}}, true // never ready
		}

		return reply{result: map[string]any{"frameId": "T1"}, after: func() { fake.event("S1", "Page.domContentEventFired", map[string]any{}) }}, true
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

	if err := tab.Open(testContext(t), "https://bad.test/"); err == nil || !strings.Contains(err.Error(), "ERR_NAME_NOT_RESOLVED") {
		t.Errorf("navigation error: %v", err)
	}

	tab.ready <- struct{}{}

	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Millisecond)
	defer cancel()

	if err := tab.Open(ctx, "https://slow.test/"); err != nil || ctx.Err() == nil {
		t.Errorf("a committed page that is never ready: %v, returned before ctx ended: %v", err, ctx.Err() == nil)
	}

	fake.setHandle(refuse("Page.navigate", "Target closed"))

	if err := tab.Open(testContext(t), "https://x.test/"); err == nil {
		t.Error("refused navigation must fail")
	}
}

// Tabs.Rewrite changes the address Open loads; the caller's address stays in its errors.
func TestOpenRewrites(t *testing.T) {
	t.Parallel()
	fake := newFake(t, func(message fakeMessage) (reply, bool) {
		return reply{result: map[string]any{"frameId": "T1", "errorText": "net::ERR_FAILED"}}, message.Method == "Page.navigate"
	})
	browser := connectWith(t, fake, &Tabs{Rewrite: func(address string) string {
		return "http://127.0.0.1:9/proxy/" + strings.TrimPrefix(address, "https://")
	}})
	browser.SetTiming(fast)

	tab, err := browser.NewTab(testContext(t), true)
	if err != nil {
		t.Fatal(err)
	}

	err = tab.Open(testContext(t), "https://jobs.test/1")
	if navigations := fake.calls("Page.navigate"); len(navigations) != 1 || navigations[0].Params["url"] != "http://127.0.0.1:9/proxy/jobs.test/1" {
		t.Errorf("navigated %+v", navigations)
	}

	if err == nil || !strings.Contains(err.Error(), "navigating to https://jobs.test/1:") {
		t.Errorf("error %v", err)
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
	if len(worlds) != 1 || worlds[0].Params["frameId"] != "T1" || worlds[0].Params["worldName"] != tab.worldName() {
		t.Fatalf("world made once per document: %v", worlds)
	}

	if strings.Contains(tab.worldName(), string(tab.TargetID)) || len(tab.worldName()) != 13 {
		t.Errorf("world name %q leaks the target id or has an odd shape", tab.worldName())
	}

	// A new top-level document drops the world; a subframe navigation does not.
	fake.event("S1", "Page.frameNavigated", map[string]any{"frame": map[string]any{"id": "SUB", "parentId": "T1", "loaderId": "L", "url": "x", "securityOrigin": "x", "mimeType": "text/html"}})

	if err := tab.Eval(testContext(t), "1", nil); err != nil || len(fake.calls("Page.createIsolatedWorld")) != 1 {
		t.Fatalf("a subframe navigation made a new world: %v", err)
	}

	fake.event("S1", "Page.frameNavigated", map[string]any{"frame": map[string]any{"id": "T1", "loaderId": "L", "url": "x", "securityOrigin": "x", "mimeType": "text/html"}})

	deadline := time.Now().Add(2 * time.Second)

	for {
		tab.mutex.Lock()
		world := tab.world
		tab.mutex.Unlock()

		if world == 0 {
			break
		}

		if time.Now().After(deadline) {
			t.Fatalf("world %d after navigation", world)
		}

		time.Sleep(5 * time.Millisecond)
	}

	if err := tab.Eval(testContext(t), "1", nil); err != nil {
		t.Fatal(err)
	}

	worlds = fake.calls("Page.createIsolatedWorld")
	if len(worlds) != 2 || worlds[1].Params["frameId"] != "T1" {
		t.Errorf("new world in the new document: %v", worlds)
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

	fake.setHandle(refuse("Page.createIsolatedWorld", "no world"))
	tab.mutex.Lock()
	tab.world = 0
	tab.mutex.Unlock()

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
// that holds load back.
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

	var state string
	if err := tab.Eval(ctx, `document.readyState`, &state); err != nil || state != "interactive" {
		t.Errorf("readyState %q %v: the slow resource did not hold load back, so this test proves nothing", state, err)
	}
}

// Against a real Chrome: a tab's main frame has the tab's id, across a navigation to another site and
// one that swaps the browsing context group (Cross-Origin-Opener-Policy), so scripts run in the page
// whatever it navigated to.
func TestMainFrameIsTheTab(t *testing.T) {
	t.Parallel()
	_, tab, ctx := chromeTab(t)
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.URL.Path == "/isolated" {
			writer.Header().Set("Cross-Origin-Opener-Policy", "same-origin")
		}

		fmt.Fprint(writer, `<title>`+request.Host+request.URL.Path+`</title>`)
	}))

	defer server.Close()

	otherSite := strings.Replace(server.URL, "127.0.0.1", "localhost", 1)

	for _, pageURL := range []string{server.URL + "/", otherSite + "/", otherSite + "/isolated", server.URL + "/isolated"} {
		if err := tab.Open(ctx, pageURL); err != nil {
			t.Fatal(err)
		}

		var tree struct {
			FrameTree struct {
				Frame struct {
					ID string `json:"id"`
				} `json:"frame"`
			} `json:"frameTree"`
		}
		if err := tab.Call(ctx, "Page.getFrameTree", nil, &tree); err != nil || tree.FrameTree.Frame.ID != string(tab.TargetID) {
			t.Errorf("%s: main frame %q, tab %s: %v", pageURL, tree.FrameTree.Frame.ID, tab.TargetID, err)
		}

		var title string
		if err := tab.Eval(ctx, `document.title`, &title); err != nil || !strings.HasSuffix(pageURL, title) {
			t.Errorf("%s: title %q %v", pageURL, title, err)
		}
	}
}
