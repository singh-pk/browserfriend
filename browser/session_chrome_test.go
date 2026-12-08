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

	port := freePort(t)
	sessionA, _ := testSession(t, port)
	sessionB, _ := testSession(t, port)

	webSocketA, err := browser.Ensure(sessionA.config())
	if err != nil {
		t.Fatal(err)
	}

	recordA, _ := os.ReadFile(sessionA.base.SessionFile)

	webSocketB, err := browser.Ensure(sessionB.config())
	if err != nil {
		t.Fatal(err)
	}

	if sessionB.config().Port == port || webSocketA == webSocketB {
		t.Fatalf("b did not move off a's port: port %d ws %s / %s", sessionB.config().Port, webSocketA, webSocketB)
	}

	if !browser.Owned(sessionA.config()) || !browser.Owned(sessionB.config()) {
		t.Fatal("ownership wrong after the move")
	}

	if record, _ := os.ReadFile(sessionA.base.SessionFile); string(record) != string(recordA) {
		t.Fatalf("a's record changed: %q -> %q", recordA, record)
	}

	if err := browser.Close(sessionB.config()); err != nil {
		t.Fatalf("b not closed: %v", err)
	}

	if !answers(port) || !browser.Owned(sessionA.config()) {
		t.Fatal("closing b touched a")
	}

	stale := sessionB.config()

	stale.Port = port
	if browser.Close(stale) == nil {
		t.Fatal("Close with b's settings on a's port did not refuse")
	}

	if !answers(port) {
		t.Fatal("b's stale settings closed a")
	}
}

// A session whose settings are pointed at another session's port neither reuses nor closes that
// browser: it moves.
func TestSessionPointedAtAnother(t *testing.T) {
	t.Parallel()
	browsertest.Require(t)

	sessionA, _ := testSession(t, freePort(t))

	sessionB, _ := testSession(t, freePort(t))
	if _, err := browser.Ensure(sessionA.config()); err != nil {
		t.Fatal(err)
	}

	webSocketB, err := browser.Ensure(sessionB.config())
	if err != nil {
		t.Fatal(err)
	}

	portB := sessionB.config().Port
	sessionA.setPort(portB)

	webSocketA, err := browser.Ensure(sessionA.config())
	if err != nil {
		t.Fatal(err)
	}

	if webSocketA == webSocketB || sessionA.config().Port == portB {
		t.Fatalf("a reused b's browser (%s) or stayed on its port", webSocketA)
	}

	if browser.WebSocketURL(sessionB.config()) != webSocketB || !browser.Owned(sessionB.config()) || !browser.Owned(sessionA.config()) {
		t.Fatal("b's browser was replaced, or one lost ownership")
	}
}

// Two sessions started at once on the same port both end up with a browser of their own: the one
// whose Chrome could not have the port (it listens on [::1], or fails) closes it and moves.
func TestSessionsStartTogetherOnOnePort(t *testing.T) {
	t.Parallel()
	browsertest.Require(t)

	port := freePort(t)
	sessionA, _ := testSession(t, port)
	sessionB, _ := testSession(t, port)

	var (
		group                  sync.WaitGroup
		webSocketA, webSocketB string
		errA, errB             error
	)

	group.Go(func() { webSocketA, errA = browser.Ensure(sessionA.config()) })
	group.Go(func() { webSocketB, errB = browser.Ensure(sessionB.config()) })
	group.Wait()

	if errA != nil || errB != nil {
		t.Fatalf("a: %v; b: %v", errA, errB)
	}

	if webSocketA == webSocketB || sessionA.config().Port == sessionB.config().Port {
		t.Fatalf("one browser for both: %s / %s", webSocketA, webSocketB)
	}

	if !browser.Owned(sessionA.config()) || !browser.Owned(sessionB.config()) {
		t.Error("a session does not own its browser")
	}
}

// Two sessions run side by side in one process, each on its own port and profile: each owns only its
// own browser, and closing one leaves the other running. Run with BF_CDP_TEST=1.
func TestSessionsSideBySideInChrome(t *testing.T) {
	t.Parallel()
	browsertest.Require(t)

	sessionA, profileA := testSession(t, freePort(t))

	sessionB, profileB := testSession(t, freePort(t))
	if profileA == profileB || sessionA.config().Port == sessionB.config().Port {
		t.Fatal("the sessions share a port or a profile")
	}

	webSocketA, err := browser.Ensure(sessionA.config())
	if err != nil {
		t.Fatal(err)
	}

	webSocketB, err := browser.Ensure(sessionB.config())
	if err != nil {
		t.Fatal(err)
	}

	if webSocketA == webSocketB || !browser.Owned(sessionA.config()) || !browser.Owned(sessionB.config()) {
		t.Fatalf("each session must own its own browser: %s %s", webSocketA, webSocketB)
	}

	// a's session pointed at b's port sees someone else's browser and leaves it alone.
	other := sessionA.config()

	other.Port = sessionB.config().Port
	if browser.Owned(other) || browser.Close(other) == nil {
		t.Fatal("a's session took b's browser for its own")
	}

	if err := browser.Close(sessionA.config()); err != nil {
		t.Fatal(err)
	}

	if answers(sessionA.config().Port) || !answers(sessionB.config().Port) || inUse(profileA) || !inUse(profileB) {
		t.Fatal("closing a's browser touched b's, or left a's running")
	}
}
