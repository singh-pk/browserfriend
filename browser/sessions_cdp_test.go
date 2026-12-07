//go:build !windows

package browser_test

import (
	"context"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/singh-pk/browserfriend/browser"
	"github.com/singh-pk/browserfriend/browser/browsertest"
	"github.com/singh-pk/browserfriend/cdp"
)

// These run sessions side by side in real headless Chrome, the ways their settings and calls can
// collide. Run with BF_CDP_TEST=1.

// leaveTab opens a tab through tabs in the browser at ws and drops the connection, so the tab is left
// open and recorded in tabs with no session attached (what Finish with ending false closes).
func leaveTab(t *testing.T, ws string, tabs *cdp.Tabs) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	b, err := cdp.Connect(ctx, ws, tabs)
	if err != nil {
		t.Fatal(err)
	}
	tab, err := b.NewTab(ctx, true)
	if err != nil {
		t.Fatal(err)
	}
	b.Close()
	return string(tab.TargetID)
}

func hasPage(t *testing.T, ws, id string) bool {
	t.Helper()
	p, err := browsertest.Pages(ws)
	if err != nil {
		t.Fatal(err)
	}
	_, ok := p[id]
	return ok
}

// Two sessions whose settings name the same port: the second moves off the first's browser, and
// finishing or closing it, even with its stale settings, leaves the first alone.
func TestSessionsSamePort(t *testing.T) {
	t.Parallel()
	browsertest.Require(t)
	p := freePort(t)
	a, _ := engineSession(t, p)
	b, _ := engineSession(t, p)
	wsA, err := browser.Ensure(a.config())
	if err != nil {
		t.Fatal(err)
	}
	recA, _ := os.ReadFile(a.base.SessionFile)
	wsB, err := browser.Ensure(b.config())
	if err != nil {
		t.Fatal(err)
	}
	if b.config().Port == p || wsA == wsB {
		t.Fatalf("b did not move off a's port: port %d ws %s / %s", b.config().Port, wsA, wsB)
	}
	if browser.CheckOwned(a.config()) != nil || browser.CheckOwned(b.config()) != nil {
		t.Fatal("ownership wrong after the move")
	}
	if rec, _ := os.ReadFile(a.base.SessionFile); string(rec) != string(recA) {
		t.Fatalf("a's record changed: %q -> %q", recA, rec)
	}
	if r := browser.Finish(b.config(), &cdp.Tabs{}, nil, true); !r.BrowserClosed {
		t.Fatalf("b not closed: %+v", r)
	}
	if !answers(p) || browser.CheckOwned(a.config()) != nil {
		t.Fatal("finishing b touched a")
	}
	stale := b.config()
	stale.Port = p
	if browser.Close(stale) == nil {
		t.Fatal("Close with b's settings on a's port did not refuse")
	}
	browser.Finish(stale, &cdp.Tabs{}, nil, true)
	if !answers(p) {
		t.Fatal("b's stale settings closed a")
	}
}

// A session whose settings are pointed at another session's port neither reuses nor closes that
// browser: it moves.
func TestSessionPointedAtAnother(t *testing.T) {
	t.Parallel()
	browsertest.Require(t)
	a, _ := engineSession(t, freePort(t))
	b, _ := engineSession(t, freePort(t))
	if _, err := browser.Ensure(a.config()); err != nil {
		t.Fatal(err)
	}
	wsB, err := browser.Ensure(b.config())
	if err != nil {
		t.Fatal(err)
	}
	pB := b.config().Port
	a.setPort(pB)
	wsA, err := browser.Ensure(a.config())
	if err != nil {
		t.Fatal(err)
	}
	if wsA == wsB || a.config().Port == pB {
		t.Fatalf("a reused b's browser (%s) or stayed on its port", wsA)
	}
	if browser.WSURL(b.config()) != wsB || browser.CheckOwned(b.config()) != nil || browser.CheckOwned(a.config()) != nil {
		t.Fatal("b's browser was replaced, or one lost ownership")
	}
}

// One registry shared by two sessions (against the advice, one per session): finishing one never
// closes or forgets the other's tabs.
func TestSessionsShareTabs(t *testing.T) {
	t.Parallel()
	browsertest.Require(t)
	a, _ := engineSession(t, freePort(t))
	b, _ := engineSession(t, freePort(t))
	wsA, err := browser.Ensure(a.config())
	if err != nil {
		t.Fatal(err)
	}
	if r := browser.Start(b.config(), nil, &cdp.Tabs{}); !r.OK { // the person's: it stays after Finish
		t.Fatal(r.Message)
	}
	wsB := browser.WSURL(b.config())
	tabs := &cdp.Tabs{}
	leaveTab(t, wsA, tabs)
	tb := leaveTab(t, wsB, tabs)
	if r := browser.Finish(a.config(), tabs, nil, false); r.TabsClosed != 1 || !r.BrowserClosed || !hasPage(t, wsB, tb) {
		t.Fatalf("Finish(a) %+v: b's tab there %v", r, hasPage(t, wsB, tb))
	}
	if r := browser.Finish(b.config(), tabs, nil, false); r.TabsClosed != 1 || hasPage(t, wsB, tb) {
		t.Errorf("Finish(b) %+v: b's left-open tab still there %v", r, hasPage(t, wsB, tb))
	}
}

// Two sessions started at once on the same port both end up with a browser of their own: the one
// whose Chrome could not have the port (it listens on [::1], or fails) closes it and moves.
func TestSessionsStartTogetherOnOnePort(t *testing.T) {
	t.Parallel()
	browsertest.Require(t)
	p := freePort(t)
	a, _ := engineSession(t, p)
	b, _ := engineSession(t, p)
	var wg sync.WaitGroup
	var wsA, wsB string
	var errA, errB error
	wg.Go(func() { wsA, errA = browser.Ensure(a.config()) })
	wg.Go(func() { wsB, errB = browser.Ensure(b.config()) })
	wg.Wait()
	if errA != nil || errB != nil {
		t.Fatalf("a: %v; b: %v", errA, errB)
	}
	if wsA == wsB || a.config().Port == b.config().Port {
		t.Fatalf("one browser for both: %s / %s", wsA, wsB)
	}
	if err := browser.CheckOwned(a.config()); err != nil {
		t.Error("a:", err)
	}
	if err := browser.CheckOwned(b.config()); err != nil {
		t.Error("b:", err)
	}
}

// The person starts b while a, started for the engine, has b's port: b moves, a's record is untouched,
// so a still closes when the engine is done and b, the person's, stays.
func TestStartOnTakenPortKeepsOthersRecord(t *testing.T) {
	t.Parallel()
	browsertest.Require(t)
	p := freePort(t)
	a, _ := engineSession(t, p)
	b, _ := engineSession(t, p)
	if _, err := browser.Ensure(a.config()); err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(a.base.SessionFile)
	if r := browser.Start(b.config(), []string{"about:blank"}, &cdp.Tabs{}); !r.OK {
		t.Fatal(r.Message)
	}
	if after, _ := os.ReadFile(a.base.SessionFile); string(before) != string(after) {
		t.Fatalf("a's record changed: %q -> %q", before, after)
	}
	if fa := browser.Finish(a.config(), &cdp.Tabs{}, nil, true); !fa.BrowserClosed {
		t.Errorf("a not closed: %+v", fa)
	}
	if fb := browser.Finish(b.config(), &cdp.Tabs{}, nil, true); fb.BrowserClosed || !answers(b.config().Port) {
		t.Errorf("b (the person's) closed: %+v", fb)
	}
}

// A tab parked for the person survives the end of the process whether or not the caller released it.
func TestParkedTabSurvives(t *testing.T) {
	t.Parallel()
	browsertest.Require(t)
	for _, release := range []bool{true, false} {
		s, _ := engineSession(t, freePort(t))
		ws, err := browser.Ensure(s.config())
		if err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		tabs := &cdp.Tabs{}
		b, err := cdp.Connect(ctx, ws, tabs)
		if err != nil {
			t.Fatal(err)
		}
		parked, err := b.NewPage(ctx)
		if err != nil {
			t.Fatal(err)
		}
		parked.Navigate(ctx, "data:text/html,<p>parked form")
		work, err := b.NewPage(ctx)
		if err != nil {
			t.Fatal(err)
		}
		work.Navigate(ctx, "data:text/html,<p>work")
		if release {
			b.Release(parked.TargetID)
		}
		b.Close()
		cancel()
		r := browser.Finish(s.config(), tabs, []string{string(parked.TargetID)}, true)
		if r.BrowserClosed || !hasPage(t, ws, string(parked.TargetID)) || hasPage(t, ws, string(work.TargetID)) {
			t.Errorf("release %v: %+v; the parked tab must stay and the work tab go", release, r)
		}
	}
}
