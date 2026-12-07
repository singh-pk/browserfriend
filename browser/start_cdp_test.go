//go:build !windows

package browser_test

import (
	"context"
	"math/rand/v2"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/singh-pk/browserfriend/browser"
	"github.com/singh-pk/browserfriend/browser/browsertest"
	"github.com/singh-pk/browserfriend/chromeproc"
	"github.com/singh-pk/browserfriend/chromeproc/chrometest"
)

// session is the settings of one test browser session: the port it keeps (SavePort writes
// it), read into a Config on every call.
type session struct {
	mu   sync.Mutex
	base browser.Config
	port int
}

// config is the session's Config as built now.
func (s *session) config() browser.Config {
	s.mu.Lock()
	defer s.mu.Unlock()
	c := s.base
	c.Port = s.port
	return c
}

func (s *session) setPort(port int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.port = port
}

// testSession is a temporary session, and its profile directory, whose browser is headless Chrome
// launched by Ensure on port, and closed when the test ends.
func testSession(t *testing.T, port int) (*session, string) {
	t.Helper()
	home := t.TempDir()
	s := &session{port: port}
	s.base = browser.Config{
		Name:        "the test browser",
		ProfileDir:  filepath.Join(home, "chrome-profile"),
		SessionFile: filepath.Join(home, "browser-session"),
		Executable:  browsertest.Exe(t),
		SavePort:    func(p int) error { s.setPort(p); return nil },
	}
	dir := s.base.ProfileDir
	t.Cleanup(func() {
		browser.Close(s.config())
		if pid := lockPID(dir); pid > 0 && strings.Contains(psArgs(pid), dir) { // still there: the test's own browser
			syscall.Kill(pid, syscall.SIGKILL)
		}
		chrometest.Gone(t, dir) // after a kill, the helpers end a moment later
	})
	return s, dir
}

// lockPID is the process in the profile's SingletonLock, or 0.
func lockPID(dir string) int {
	target, err := os.Readlink(filepath.Join(dir, "SingletonLock"))
	if err != nil {
		return 0
	}
	pid, _ := strconv.Atoi(target[strings.LastIndex(target, "-")+1:])
	return pid
}

func psArgs(pid int) string {
	b, _ := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/cmdline")
	if len(b) > 0 {
		return string(b)
	}
	out, _ := execOutput("/bin/ps", "-ww", "-o", "args=", "-p", strconv.Itoa(pid))
	return out
}

// freePort is a local port free now, for a browser the test starts on it. It comes from 20000-29999,
// below the range the system hands out for port 0 (49152 up on macOS, 32768 up on Linux), so no other
// test's listener or Chrome on port 0 can take it in between; only another freePort could, one in ten
// thousand.
func freePort(t *testing.T) int {
	t.Helper()
	for range 100 {
		port := 20000 + rand.IntN(10000)
		if l, err := net.Listen("tcp", "127.0.0.1:"+strconv.Itoa(port)); err == nil {
			l.Close()
			return port
		}
	}
	t.Fatal("no free port in 20000-29999")
	return 0
}

func answers(port int) bool {
	c := http.Client{Timeout: 2 * time.Second}
	res, err := c.Get("http://127.0.0.1:" + strconv.Itoa(port) + "/json/version")
	if err != nil {
		return false
	}
	res.Body.Close()
	return res.StatusCode == 200
}

func alive(pid int) bool { return syscall.Kill(pid, 0) == nil }

// inUse reports whether a live process holds the profile's SingletonLock.
func inUse(dir string) bool {
	pid := lockPID(dir)
	return pid > 0 && alive(pid)
}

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

// A throwaway headless Chrome (printing a PDF, drawing an image) leaves no process and no profile
// behind. Run with BF_CDP_TEST=1.
func TestHeadlessLeavesNothing(t *testing.T) {
	t.Parallel()
	browsertest.Require(t)
	exe := browsertest.Chrome(t)
	tmp := t.TempDir()
	ws, stop, err := browser.Headless(context.Background(), exe, tmp, "product-print-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(stop) // a failed check below must not leave Chrome running
	entries, _ := os.ReadDir(tmp)
	up := false
	for deadline := time.Now().Add(10 * time.Second); !up && time.Now().Before(deadline); {
		up = answers(wsPort(ws)) // a Chrome busy under parallel load can miss one probe
	}
	if len(entries) != 1 || !strings.HasPrefix(entries[0].Name(), "product-print-") || !up {
		t.Fatalf("headless Chrome not running in its own profile: %v", entries)
	}
	profileDir := filepath.Join(tmp, entries[0].Name())
	stop()
	if entries, _ := os.ReadDir(tmp); len(entries) != 0 {
		t.Errorf("left behind: %v", entries)
	}
	if pids := chromeproc.On(profileDir); len(pids) > 0 {
		t.Errorf("processes left running: %v", pids)
	}
}

func wsPort(ws string) int {
	u, _ := url.Parse(ws)
	p, _ := strconv.Atoi(u.Port())
	return p
}

func execOutput(name string, args ...string) (string, error) {
	out, err := exec.Command(name, args...).Output()
	return string(out), err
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
