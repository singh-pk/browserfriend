package cdp

import (
	"context"
	"errors"
	"strings"
	"testing"
)

// Drag moves to the start, presses, moves with the button held, and releases at the end.
func TestDrag(t *testing.T) {
	t.Parallel()
	f := newFake(t, nil)
	_, tab := newTab(t, f)
	if err := tab.Drag(ctxT(t), 100, 120, 400, 380); err != nil {
		t.Fatal(err)
	}
	in := inputs(f)
	var press, release int = -1, -1
	for i, m := range in {
		switch m.Params["type"] {
		case "mousePressed":
			press = i
		case "mouseReleased":
			release = i
		}
	}
	if press < 1 || release != len(in)-1 || release-press < 2 {
		t.Fatalf("press at %d, release at %d of %d events", press, release, len(in))
	}
	if p := in[press].Params; p["x"] != 100.0 || p["y"] != 120.0 || p["buttons"] != 1.0 {
		t.Errorf("press %v", p)
	}
	for _, m := range in[press+1 : release] {
		if m.Params["type"] != "mouseMoved" || m.Params["buttons"] != 1.0 {
			t.Errorf("held move %v", m.Params)
		}
	}
	if r := in[release].Params; r["x"] != 400.0 || r["y"] != 380.0 || r["buttons"] != 0.0 {
		t.Errorf("release %v", r)
	}
	if x, y := tab.Pointer(); x != 400 || y != 380 {
		t.Errorf("pointer %v,%v", x, y)
	}
}

// ShowPerson opens the page in front through the sandbox, without focus, and does not record it as one
// of the engine's tabs.
func TestShowPersonLoadsThroughTheSandbox(t *testing.T) {
	t.Parallel()
	f := newFake(t, nil)
	tabs := NewTabs(func(u string) string { return "http://127.0.0.1:9/proxy/" + strings.TrimPrefix(u, "https://") })
	b, err := Connect(context.Background(), f.ws, tabs)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { b.Close() })
	if err := b.ShowPerson(ctxT(t), "https://example.com/a?b=1"); err != nil {
		t.Fatal(err)
	}
	p := f.calls("Target.createTarget")[0].Params
	if p["url"] != "http://127.0.0.1:9/proxy/example.com/a?b=1" || p["background"] != false || p["focus"] != false {
		t.Errorf("create params %v", p)
	}
	if got := CloseLeftOpen(ctxT(t), b); len(got) != 0 {
		t.Errorf("the person's tab was recorded as the engine's: closed %v", got)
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
	b.SetTiming(Timing{Pace: 0, InputAckMs: 8000})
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

// Navigate loads the page at the registry's rewrite of its URL, as every page the engine opens does.
func TestNavigateLoadsThroughTheRewrite(t *testing.T) {
	t.Parallel()
	f := newFake(t, nil)
	f.handle = func(m fakeMsg) (reply, bool) {
		if m.Method != "Page.navigate" {
			return reply{}, false
		}
		return reply{result: map[string]any{"frameId": "F9"}, after: func() { f.event("S1", "Page.loadEventFired", map[string]any{}) }}, true
	}
	b, err := Connect(context.Background(), f.ws, NewTabs(func(u string) string { return "http://sandbox.test/proxy?u=" + u }))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { b.Close() })
	b.SetTiming(Timing{Pace: 0, InputAckMs: 8000})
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
