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

	listener, err := net.Listen("tcp", "127.0.0.1:0") // another program, which says nothing
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()

	taken := listener.Addr().(*net.TCPAddr).Port
	settings, profile := testSession(t, taken)

	webSocket, err := browser.Ensure(settings.config())
	if err != nil {
		t.Fatal(err)
	}

	moved := settings.config().Port
	if moved == taken || !strings.Contains(webSocket, ":"+strconv.Itoa(moved)+"/") || !owned(settings.config()) {
		t.Fatalf("not moved off the taken port %d: now %d, ws %s", taken, moved, webSocket)
	}

	if connection, err := net.Dial("tcp", listener.Addr().String()); err != nil {
		t.Fatal("the other program lost its port")
	} else {
		connection.Close()
	}

	// Its own browser answering is reused.
	first := lockPID(profile)
	if again, err := browser.Ensure(settings.config()); err != nil || again != webSocket || lockPID(profile) != first {
		t.Fatalf("own browser not reused: %s %v", again, err)
	}

	// Hung (stopped: the port still takes connections, nothing answers): closed and started again.
	if err := syscall.Kill(first, syscall.SIGSTOP); err != nil {
		t.Fatal(err)
	}

	fresh, err := browser.Ensure(settings.config())
	if err != nil {
		t.Fatal(err)
	}

	// The port may have moved again: on a busy computer the hung browser's port can still be taken for a
	// moment after it has ended, and a taken port is moved off.
	if fresh == webSocket || lockPID(profile) == first || !owned(settings.config()) {
		t.Fatalf("hung browser not replaced: ws %s (was %s), pid %d (was %d)", fresh, webSocket, lockPID(profile), first)
	}

	if alive(first) && strings.Contains(commandLine(first), profile) {
		t.Fatalf("the hung browser %d still runs on the profile", first)
	}

	// The person's own Chrome on the port: left running, the session moves again.
	if err := browser.Close(settings.config()); err != nil {
		t.Fatal(err)
	}

	theirs := browsertest.Throwaway(t)
	parsed, _ := url.Parse(theirs)
	theirPort, _ := strconv.Atoi(parsed.Port())
	settings.setPort(theirPort)

	if _, err := browser.Ensure(settings.config()); err != nil {
		t.Fatal(err)
	}

	if settings.config().Port == theirPort || !owned(settings.config()) {
		t.Fatalf("not moved off the person's Chrome: port %d", settings.config().Port)
	}

	if !answers(theirPort) {
		t.Fatal("the person's Chrome was closed")
	}
}
