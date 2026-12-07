package browser

import (
	"errors"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"testing"
)

// Every combination of what is on the port and the profile gets one answer, and only a browser on the
// session's profile is ever closed.
func TestDecidePort(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name string
		s    PortState
		want PortAction
	}{
		{"nothing there", PortState{}, Launch},
		{"our browser answers", PortState{Busy: true, Answers: true, Owned: true, OursAlive: true}, Reuse},
		{"our browser answers, recorded only", PortState{Busy: true, Answers: true, Owned: true}, Reuse},
		{"our browser hung on the port", PortState{Busy: true, OursAlive: true}, CloseStale},
		{"our browser alive without its port", PortState{OursAlive: true}, CloseStale},
		{"another Chrome on the port, ours running elsewhere", PortState{Busy: true, Answers: true, OursAlive: true}, CloseStale},
		{"the person's Chrome on the port", PortState{Busy: true, Answers: true}, MovePort},
		{"another program on the port", PortState{Busy: true}, MovePort},
		{"profile held by something unknown", PortState{Locked: true}, Refuse},
		{"profile held by something unknown, port taken", PortState{Busy: true, Answers: true, Locked: true}, Refuse},
	} {
		if got := DecidePort(c.s); got != c.want {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}

func TestOwnsProfile(t *testing.T) {
	t.Parallel()
	dir := "/Users/me/.product/sessions/a/chrome-profile"
	for _, c := range []struct {
		args []string
		want bool
	}{
		{[]string{"/Applications/Google Chrome.app/Contents/MacOS/Google Chrome", "--remote-debugging-port=9333", "--user-data-dir=" + dir, "--no-first-run"}, true},
		{[]string{"chrome", "--user-data-dir=" + dir}, true},
		{[]string{"chrome", "--user-data-dir=" + dir + "-old", "--no-first-run"}, false},
		{[]string{"chrome", "--user-data-dir=" + dir + "2"}, false},
		{[]string{"chrome", "--user-data-dir=" + dir + " 2"}, false}, // a folder named "chrome-profile 2"
		{[]string{"chrome", "--user-data-dir=/tmp/other"}, false},
		{[]string{"vim", "--user-data-dir=" + dir + ".txt"}, false},
		{[]string{"vim", "notes.txt"}, false},
	} {
		if got := ownsProfile(c.args, dir); got != c.want {
			t.Errorf("%q: %v, want %v", c.args, got, c.want)
		}
	}
}

// fakeHolder starts a process of the test's own whose command line names the profile, and points the
// profile's SingletonLock at it, as a browser running on the profile would.
func fakeHolder(t *testing.T, dir string, args ...string) *exec.Cmd {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("Chrome's lock on Windows names no process")
	}
	cmd := exec.Command("/bin/sh", append([]string{"-c", "read x", "sh", "--user-data-dir=" + dir}, args...)...)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	exited := make(chan struct{})
	go func() { cmd.Wait(); close(exited) }()
	t.Cleanup(func() { stdin.Close(); <-exited })
	lockTo(t, dir, cmd.Process.Pid)
	return cmd
}

func lockTo(t *testing.T, dir string, pid int) {
	t.Helper()
	host, _ := os.Hostname()
	os.MkdirAll(dir, 0o755)
	lock := filepath.Join(dir, "SingletonLock")
	os.Remove(lock)
	if err := os.Symlink(host+"-"+strconv.Itoa(pid), lock); err != nil {
		t.Skip("no symlinks here:", err)
	}
}

// The lock's process counts as the browser only while it lives and was started on this profile, whatever
// host name the lock gives (macOS renames the computer): a pid now used by another program, or a process
// that is gone, does not.
func TestHolder(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	if _, st := holder(dir); st != noHolder {
		t.Fatalf("no lock: %v", st)
	}
	h := fakeHolder(t, dir)
	if pid, st := holder(dir); st != ourHolder || pid != h.Process.Pid {
		t.Errorf("live browser on the profile: %d %v", pid, st)
	}
	lockTo(t, dir, os.Getpid()) // a live process, not started on the profile
	if _, st := holder(dir); st != noHolder {
		t.Errorf("a pid given to another program: %v", st)
	}
	os.Remove(filepath.Join(dir, "SingletonLock"))
	os.Symlink("old-host-name-"+strconv.Itoa(h.Process.Pid), filepath.Join(dir, "SingletonLock"))
	if pid, st := holder(dir); st != ourHolder || pid != h.Process.Pid {
		t.Errorf("a lock naming the computer's old host name, held by the live browser here: %d %v", pid, st)
	}
	lockTo(t, dir, 2147483646)
	if _, st := holder(dir); st != noHolder {
		t.Errorf("a process that is gone: %v", st)
	}
}

// A browser on the profile that does not answer is stopped, and holder sees it gone.
func TestStopProcess(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	h := fakeHolder(t, dir)
	if err := stopProcess(Config{ProfileDir: dir}, h.Process.Pid); err != nil {
		t.Fatal(err)
	}
	if _, st := holder(dir); st != noHolder {
		t.Errorf("still held: %v", st)
	}
}

// The probes report what is there: a plain listener is busy but no browser; the session's browser
// answers and is owned; a browser process on the profile is found when nothing answers.
func TestProbePort(t *testing.T) {
	t.Parallel()
	c := tempConfig(t)
	dir := c.ProfileDir
	c.Port = silentListener(t)
	if s := probePort(c); !s.Busy || s.Answers || s.OursAlive || DecidePort(s) != MovePort {
		t.Errorf("plain listener: %+v", s)
	}
	held := fakeHolder(t, dir)
	if s := probePort(c); !s.Busy || !s.OursAlive || s.holderPID != held.Process.Pid || DecidePort(s) != CloseStale {
		t.Errorf("hung browser on the profile: %+v", s)
	}

	f := newFakeBrowser(t)
	recordSession(c, f.ws, false)
	if s := probePort(f.config(c)); !s.Answers || !s.Owned || DecidePort(s) != Reuse {
		t.Errorf("own browser: %+v", s)
	}
	c.Port = closedPort(t)
	os.Remove(filepath.Join(dir, "SingletonLock"))
	if s := probePort(c); s.Busy || DecidePort(s) != Launch {
		t.Errorf("free port: %+v", s)
	}
}

// silentListener is a port that accepts connections and says nothing, like a hung browser or another
// program, open until the test ends.
func silentListener(t *testing.T) int {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			defer c.Close()
		}
	}()
	return l.Addr().(*net.TCPAddr).Port
}

// When the system cannot say what process holds the profile (no ps, no /proc), the profile counts as
// held by something unknown and start asks the person (Refuse): it neither launches a second browser
// on the profile nor stops a process it cannot check.
func TestHolderLookupFails(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	lockTo(t, dir, os.Getpid())
	failing := func(int) ([]string, bool, error) { return nil, false, errors.New("ps: not found") }
	pid, st := holderWith(dir, failing)
	if st != unknownHolder || pid != 0 {
		t.Fatalf("lookup failed: pid %d state %v", pid, st)
	}
	if a := DecidePort(PortState{Locked: st == unknownHolder, OursAlive: st == ourHolder}); a != Refuse {
		t.Errorf("decided %v, want Refuse", a)
	}
	if a := DecidePort(PortState{Busy: true, Locked: true}); a != Refuse {
		t.Errorf("busy port, unknown holder: %v", a)
	}
}

// A lock left by a crash whose pid now belongs to a system process (pid 1, another user's, whose
// arguments may be unreadable) is not the browser: the profile is free and the browser launches.
func TestHolderReusedBySystemProcess(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" || os.Getuid() == 0 {
		t.Skip("needs a process of another user")
	}
	dir := t.TempDir()
	lockTo(t, dir, 1)
	if pid, st := holder(dir); st != noHolder || pid != 0 {
		t.Errorf("pid 1 taken for the holder: %d %v", pid, st)
	}
	c := tempConfig(t)
	c.ProfileDir = dir
	c.Port = closedPort(t)
	if s := probePort(c); DecidePort(s) != Launch {
		t.Errorf("decided %v on %+v, want Launch", DecidePort(s), s)
	}
}
