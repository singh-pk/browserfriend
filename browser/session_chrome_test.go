//go:build !windows

package browser_test

import (
	"os"
	"sync"
	"testing"

	"github.com/singh-pk/browserfriend/browser"
	"github.com/singh-pk/browserfriend/browser/browsertest"
)

// These run sessions side by side in real headless Chrome, the ways their settings and calls can
// collide. Run with BF_CDP_TEST=1.

// Two sessions whose settings name the same port: the second moves off the first's browser, and
// closing it, even with its stale settings, leaves the first alone.
func TestSessionsSamePort(t *testing.T) {
	t.Parallel()
	browsertest.Require(t)
	p := freePort(t)
	a, _ := testSession(t, p)
	b, _ := testSession(t, p)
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
	if !browser.Owned(a.config()) || !browser.Owned(b.config()) {
		t.Fatal("ownership wrong after the move")
	}
	if rec, _ := os.ReadFile(a.base.SessionFile); string(rec) != string(recA) {
		t.Fatalf("a's record changed: %q -> %q", recA, rec)
	}
	if err := browser.Close(b.config()); err != nil {
		t.Fatalf("b not closed: %v", err)
	}
	if !answers(p) || !browser.Owned(a.config()) {
		t.Fatal("closing b touched a")
	}
	stale := b.config()
	stale.Port = p
	if browser.Close(stale) == nil {
		t.Fatal("Close with b's settings on a's port did not refuse")
	}
	if !answers(p) {
		t.Fatal("b's stale settings closed a")
	}
}

// A session whose settings are pointed at another session's port neither reuses nor closes that
// browser: it moves.
func TestSessionPointedAtAnother(t *testing.T) {
	t.Parallel()
	browsertest.Require(t)
	a, _ := testSession(t, freePort(t))
	b, _ := testSession(t, freePort(t))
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
	if browser.WebSocketURL(b.config()) != wsB || !browser.Owned(b.config()) || !browser.Owned(a.config()) {
		t.Fatal("b's browser was replaced, or one lost ownership")
	}
}

// Two sessions started at once on the same port both end up with a browser of their own: the one
// whose Chrome could not have the port (it listens on [::1], or fails) closes it and moves.
func TestSessionsStartTogetherOnOnePort(t *testing.T) {
	t.Parallel()
	browsertest.Require(t)
	p := freePort(t)
	a, _ := testSession(t, p)
	b, _ := testSession(t, p)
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
	if !browser.Owned(a.config()) || !browser.Owned(b.config()) {
		t.Error("a session does not own its browser")
	}
}

// Two sessions run side by side in one process, each on its own port and profile: each owns only its
// own browser, and closing one leaves the other running. Run with BF_CDP_TEST=1.
func TestSessionsSideBySideInChrome(t *testing.T) {
	t.Parallel()
	browsertest.Require(t)
	a, dirA := testSession(t, freePort(t))
	b, dirB := testSession(t, freePort(t))
	if dirA == dirB || a.config().Port == b.config().Port {
		t.Fatal("the sessions share a port or a profile")
	}
	wsA, err := browser.Ensure(a.config())
	if err != nil {
		t.Fatal(err)
	}
	wsB, err := browser.Ensure(b.config())
	if err != nil {
		t.Fatal(err)
	}
	if wsA == wsB || !browser.Owned(a.config()) || !browser.Owned(b.config()) {
		t.Fatalf("each session must own its own browser: %s %s", wsA, wsB)
	}
	// a's session pointed at b's port sees someone else's browser and leaves it alone.
	other := a.config()
	other.Port = b.config().Port
	if browser.Owned(other) || browser.Close(other) == nil {
		t.Fatal("a's session took b's browser for its own")
	}
	if err := browser.Close(a.config()); err != nil {
		t.Fatal(err)
	}
	if answers(a.config().Port) || !answers(b.config().Port) || inUse(dirA) || !inUse(dirB) {
		t.Fatal("closing a's browser touched b's, or left a's running")
	}
}
