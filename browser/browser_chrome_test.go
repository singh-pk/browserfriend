//go:build !windows

package browser_test

import (
	"net"
	"net/url"
	"strconv"
	"strings"
	"syscall"
	"testing"

	"github.com/singh-pk/browserfriend/browser"
	"github.com/singh-pk/browserfriend/browser/browsertest"
)

// A busy debugging port, decided without asking: another program keeps it and the session moves to a
// free port, saved to the profile; its own browser is reused; its own browser hung on the port is
// closed and started again; the person's own Chrome on the port is never touched. Run with
// BF_CDP_TEST=1.
func TestBusyPortInChrome(t *testing.T) {
	t.Parallel()
	browsertest.Require(t)
	l, err := net.Listen("tcp", "127.0.0.1:0") // another program, which says nothing
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	taken := l.Addr().(*net.TCPAddr).Port
	s, dir := testSession(t, taken)

	ws, err := browser.Ensure(s.config())
	if err != nil {
		t.Fatal(err)
	}
	moved := s.config().Port
	if moved == taken || !strings.Contains(ws, ":"+strconv.Itoa(moved)+"/") || !browser.Owned(s.config()) {
		t.Fatalf("not moved off the taken port %d: now %d, ws %s", taken, moved, ws)
	}
	if c, err := net.Dial("tcp", l.Addr().String()); err != nil {
		t.Fatal("the other program lost its port")
	} else {
		c.Close()
	}

	// Its own browser answering is reused.
	first := lockPID(dir)
	if again, err := browser.Ensure(s.config()); err != nil || again != ws || lockPID(dir) != first {
		t.Fatalf("own browser not reused: %s %v", again, err)
	}

	// Hung (stopped: the port still takes connections, nothing answers): closed and started again.
	if err := syscall.Kill(first, syscall.SIGSTOP); err != nil {
		t.Fatal(err)
	}
	fresh, err := browser.Ensure(s.config())
	if err != nil {
		t.Fatal(err)
	}
	if fresh == ws || s.config().Port != moved || lockPID(dir) == first || alive(first) && strings.Contains(psArgs(first), dir) {
		t.Fatalf("hung browser not replaced: ws %s (was %s), port %d, pid %d (was %d)", fresh, ws, s.config().Port, lockPID(dir), first)
	}

	// The person's own Chrome on the port: left running, the session moves again.
	if err := browser.Close(s.config()); err != nil {
		t.Fatal(err)
	}
	theirs := browsertest.Throwaway(t)
	u, _ := url.Parse(theirs)
	their, _ := strconv.Atoi(u.Port())
	s.setPort(their)
	if _, err := browser.Ensure(s.config()); err != nil {
		t.Fatal(err)
	}
	if s.config().Port == their || !browser.Owned(s.config()) {
		t.Fatalf("not moved off the person's Chrome: port %d", s.config().Port)
	}
	if !answers(their) {
		t.Fatal("the person's Chrome was closed")
	}
}
