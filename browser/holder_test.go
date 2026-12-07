package browser

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"testing"
	"time"
)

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
	lockLink(t, dir, "old-host-name-"+strconv.Itoa(h.Process.Pid))
	if pid, st := holder(dir); st != ourHolder || pid != h.Process.Pid {
		t.Errorf("a lock naming the computer's old host name, held by the live browser here: %d %v", pid, st)
	}
	lockTo(t, dir, 2147483646)
	if _, st := holder(dir); st != noHolder {
		t.Errorf("a process that is gone: %v", st)
	}
}

// A lockfile that cannot be removed (Chrome on Windows, running) holds the profile with no process to
// check; one left by a browser that is gone is removed and holds nothing.
func TestHolderLockfile(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "lockfile"), nil, 0o600)
	if _, st := holder(dir); st != noHolder || exists(filepath.Join(dir, "lockfile")) {
		t.Errorf("a stale lockfile: %v", st)
	}
	holdLockfile(t, dir)
	if pid, st := holder(dir); st != unknownHolder || pid != 0 {
		t.Errorf("a held lockfile: %d %v", pid, st)
	}
}

// When the system cannot say what process holds the profile (no ps, no /proc), the profile counts as
// held by something unknown and Ensure asks the person (Refuse): it neither launches a second browser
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
	c := quietConfig(t)
	lockTo(t, c.ProfileDir, 1)
	if pid, st := holder(c.ProfileDir); st != noHolder || pid != 0 {
		t.Errorf("pid 1 taken for the holder: %d %v", pid, st)
	}
	if s := probePort(c); DecidePort(s) != Launch {
		t.Errorf("decided %v on %+v, want Launch", DecidePort(s), s)
	}
}

// The pid is the number after the last "-" of the lock's "host-pid"; anything else names no process.
func TestLockTargetPID(t *testing.T) {
	t.Parallel()
	for target, want := range map[string]int{
		"myhost-42":        42,
		"my-host.local-42": 42,
		"old-host-name-7":  7,
		"myhost-0":         0,
		"myhost-abc":       0,
		"myhost":           0,
		"myhost-":          0,
	} {
		pid, ok := lockTargetPID(target)
		if pid != want || ok != (want > 0) {
			t.Errorf("lockTargetPID(%q) = %d %v, want %d", target, pid, ok, want)
		}
	}
	if _, ok := lockPID(t.TempDir()); ok {
		t.Error("a pid from a profile with no lock")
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

func TestIsHelper(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		args []string
		want bool
	}{
		{[]string{"chrome", "--type=renderer", "--user-data-dir=/p"}, true},
		{[]string{"chrome", "--user-data-dir=/p"}, false},
		{[]string{"chrome", "--user-data-dir=/p/--type=x"}, false},
		{[]string{"chrome", "--typed"}, false},
	} {
		if got := isHelper(tc.args); got != tc.want {
			t.Errorf("isHelper(%q) = %v", tc.args, got)
		}
	}
}

// A hung browser's pid is signalled only when it is a real process other than this one: kill(0) and
// kill(-1) would reach this process's group or every process of the person's.
func TestStoppable(t *testing.T) {
	t.Parallel()
	for _, pid := range []int{0, -1, -42, os.Getpid()} {
		if stoppable(pid) {
			t.Errorf("pid %d stoppable", pid)
		}
	}
	if !stoppable(os.Getpid() + 1) {
		t.Error("another pid refused")
	}
}

// waitFor checks at once, and gives up once its time has passed.
func TestWaitFor(t *testing.T) {
	t.Parallel()
	n := 0
	if !waitFor(time.Hour, func() bool { n++; return true }) || n != 1 {
		t.Errorf("a condition that holds: checked %d times", n)
	}
	start := time.Now()
	if waitFor(150*time.Millisecond, func() bool { return false }) || time.Since(start) < 150*time.Millisecond {
		t.Errorf("gave up after %v", time.Since(start))
	}
}

// helpersOn lists the helpers on exactly the profile, and browserOn the browser itself: not those on
// another profile, or on one inside this folder. exited waits for both.
func TestHelpersOn(t *testing.T) {
	t.Parallel()
	dir := quietConfig(t).ProfileDir
	helper := fakeProcess(t, dir, "--type=renderer")
	fakeProcess(t, dir+" 2", "--type=renderer")
	waiting(t, ":", "--type=renderer", "--user-data-dir="+dir+"/inner")
	if got := helpersOn(dir); !slices.Equal(got, []int{helper.Process.Pid}) {
		t.Fatalf("helpers on the profile: %v, want only %d", got, helper.Process.Pid)
	}
	if browserOn(dir) || exited(0, dir) {
		t.Error("a helper alone counts as the browser, or as nothing")
	}

	browser := fakeProcess(t, dir)
	if !browserOn(dir) || exited(browser.Process.Pid, dir) {
		t.Error("the browser on the profile was not seen")
	}
	if !exited(0, t.TempDir()) || !exited(2147483646, t.TempDir()) {
		t.Error("a profile with no process on it")
	}
}

// endHelpers ends the helpers left on a profile by a browser that is gone, and leaves a profile with a
// browser on it alone.
func TestEndHelpers(t *testing.T) {
	t.Parallel()
	c := quietConfig(t)
	if err := endHelpers(c); err != nil {
		t.Fatalf("nothing on the profile: %v", err)
	}
	helper := fakeProcess(t, c.ProfileDir, "--type=renderer")
	browser := fakeProcess(t, c.ProfileDir)
	if err := endHelpers(c); err != nil || !alive(t, helper.Process.Pid) {
		t.Fatalf("with the browser on the profile: %v", err)
	}
	browser.Process.Kill()
	if !waitFor(2*time.Second, func() bool { return !browserOn(c.ProfileDir) }) {
		t.Fatal("the browser did not end")
	}
	if err := endHelpers(c); err != nil || alive(t, helper.Process.Pid) {
		t.Errorf("left helper: %v", err)
	}
}
