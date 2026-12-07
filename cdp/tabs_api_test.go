package cdp

import (
	"context"
	"errors"
	"testing"
)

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

// Navigate loads the page at the registry's rewrite of its URL, as every page does.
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
