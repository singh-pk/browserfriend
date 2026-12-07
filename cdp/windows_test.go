package cdp

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"
)

// pageWorld is a fake browser that creates numbered targets and lists the ones not closed.
func pageWorld(t *testing.T) (*fakeChrome, func(id string)) {
	t.Helper()
	var mu sync.Mutex
	n, open := 0, map[string]bool{}
	f := newFake(t, func(m fakeMsg) (reply, bool) {
		mu.Lock()
		defer mu.Unlock()
		switch m.Method {
		case "Target.createTarget":
			n++
			id := fmt.Sprintf("T%d", n)
			open[id] = true
			return reply{result: map[string]any{"targetId": id}}, true
		case "Target.attachToTarget":
			return reply{result: map[string]any{"sessionId": "S" + m.Params["targetId"].(string)}}, true
		case "Target.closeTarget":
			delete(open, m.Params["targetId"].(string))
			return reply{result: map[string]any{}}, true
		case "Target.getTargets":
			infos := []any{map[string]any{"targetId": "USER", "type": "page"}} // the person's own tab
			for id := range open {
				infos = append(infos, map[string]any{"targetId": id, "type": "page"})
			}
			return reply{result: map[string]any{"targetInfos": infos}}, true
		}
		return reply{}, false
	})
	gone := func(id string) { // the person closes a tab by hand
		mu.Lock()
		delete(open, id)
		mu.Unlock()
	}
	return f, gone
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
	}{
		{"normal", "visible", false, false},
		{"minimized", "visible", true, false},
		{"normal", "hidden", false, true},
	} {
		f := newFake(t, func(m fakeMsg) (reply, bool) {
			switch m.Method {
			case "Browser.getWindowForTarget":
				return reply{result: map[string]any{"windowId": 5, "bounds": map[string]any{"windowState": tc.state}}}, true
			case "Runtime.evaluate":
				return reply{result: map[string]any{"result": map[string]any{"type": "string", "value": tc.visibility}}}, true
			}
			return reply{}, false
		})
		_, tab := newTab(t, f)
		if err := tab.Show(ctxT(t)); errors.Is(err, ErrHidden) != tc.hidden {
			t.Errorf("%s/%s: Show %v, want hidden %v", tc.state, tc.visibility, err, tc.hidden)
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

// Input to a tab hidden behind another tab is not acknowledged; the engine gives up with ErrHidden
// instead of bringing the tab forward.
func TestInputToHiddenTabFailsWithoutFocus(t *testing.T) {
	t.Parallel()
	f := newFake(t, func(m fakeMsg) (reply, bool) {
		switch m.Method {
		case "Input.dispatchKeyEvent":
			return reply{drop: true}, true
		case "Browser.getWindowForTarget":
			return reply{result: map[string]any{"windowId": 5, "bounds": map[string]any{"windowState": "normal"}}}, true
		case "Runtime.evaluate":
			return reply{result: map[string]any{"result": map[string]any{"type": "string", "value": "hidden"}}}, true
		}
		return reply{}, false
	})
	b, tab := newTab(t, f)
	b.SetTiming(Timing{InputAckMs: 100})
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if err := tab.Press(ctx, "Enter"); !errors.Is(err, ErrHidden) {
		t.Fatalf("press in a hidden tab: %v", err)
	}
	if len(f.calls("Page.bringToFront")) != 0 || len(f.calls("Input.dispatchKeyEvent")) != 1 {
		t.Errorf("protocol: %v", f.methods())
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

// A released tab (a parked form waiting for the person) stays open but no longer keeps the next page
// out of its window.
func TestReleaseFreesTheWindow(t *testing.T) {
	t.Parallel()
	f, _ := pageWorld(t)
	b := connect(t, f)
	parked, err := b.NewPage(ctxT(t))
	if err != nil {
		t.Fatal(err)
	}
	b.Release(parked.TargetID)
	if _, err := b.NewPage(ctxT(t)); err != nil {
		t.Fatal(err)
	}
	if p := f.calls("Target.createTarget")[1].Params; p["newWindow"] != nil || p["focus"] != false {
		t.Errorf("after Release the next page should share the window: %v", p)
	}
	if len(f.calls("Target.closeTarget")) != 0 {
		t.Error("Release closed the tab")
	}
}

// Targets lists every target; Pages keeps the page tabs by id with their URLs.
func TestTargetsAndPages(t *testing.T) {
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
	pages, err := b.Pages(ctxT(t))
	if err != nil || len(pages) != 2 || pages["P1"] != "https://a.example/" || pages["P2"] != "about:blank" {
		t.Errorf("Pages = %v, %v", pages, err)
	}
	failing := connect(t, newFake(t, func(m fakeMsg) (reply, bool) { return reply{err: "no"}, m.Method == "Target.getTargets" }))
	if _, err := failing.Pages(ctxT(t)); err == nil {
		t.Error("Pages hid the browser's error")
	}
}
