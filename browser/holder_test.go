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

	profile := t.TempDir()
	if _, held := holder(profile); held != noHolder {
		t.Fatalf("no lock: %v", held)
	}

	holding := fakeHolder(t, profile)
	if pid, held := holder(profile); held != ourHolder || pid != holding.Process.Pid {
		t.Errorf("live browser on the profile: %d %v", pid, held)
	}

	lockTo(t, profile, os.Getpid()) // a live process, not started on the profile

	if _, held := holder(profile); held != noHolder {
		t.Errorf("a pid given to another program: %v", held)
	}

	lockLink(t, profile, "old-host-name-"+strconv.Itoa(holding.Process.Pid))

	if pid, held := holder(profile); held != ourHolder || pid != holding.Process.Pid {
		t.Errorf("a lock naming the computer's old host name, held by the live browser here: %d %v", pid, held)
	}

	lockTo(t, profile, 2147483646)

	if _, held := holder(profile); held != noHolder {
		t.Errorf("a process that is gone: %v", held)
	}
}

// A lockfile that cannot be removed (Chrome on Windows, running) holds the profile with no process to
// check; one left by a browser that is gone is removed and holds nothing.
func TestHolderLockfile(t *testing.T) {
	t.Parallel()

	profile := t.TempDir()
	os.WriteFile(filepath.Join(profile, "lockfile"), nil, 0o600)

	if _, held := holder(profile); held != noHolder || exists(filepath.Join(profile, "lockfile")) {
		t.Errorf("a stale lockfile: %v", held)
	}

	holdLockfile(t, profile)

	if pid, held := holder(profile); held != unknownHolder || pid != 0 {
		t.Errorf("a held lockfile: %d %v", pid, held)
	}
}

// When the system cannot say what process holds the profile (no ps, no /proc), the profile counts as
// held by something unknown and Ensure asks the person (Refuse): it neither launches a second browser
// on the profile nor stops a process it cannot check.
func TestHolderLookupFails(t *testing.T) {
	t.Parallel()

	profile := t.TempDir()
	lockTo(t, profile, os.Getpid())

	failing := func(int) ([]string, bool, error) { return nil, false, errors.New("ps: not found") }

	pid, held := holderWith(profile, failing)
	if held != unknownHolder || pid != 0 {
		t.Fatalf("lookup failed: pid %d state %v", pid, held)
	}

	if action := DecidePort(PortState{Locked: held == unknownHolder, OursAlive: held == ourHolder}); action != Refuse {
		t.Errorf("decided %v, want Refuse", action)
	}

	if action := DecidePort(PortState{Busy: true, Locked: true}); action != Refuse {
		t.Errorf("busy port, unknown holder: %v", action)
	}
}

// A lock left by a crash whose pid now belongs to a system process (pid 1, another user's, whose
// arguments may be unreadable) is not the browser: the profile is free and the browser launches.
func TestHolderReusedBySystemProcess(t *testing.T) {
	t.Parallel()

	if runtime.GOOS == "windows" || os.Getuid() == 0 {
		t.Skip("needs a process of another user")
	}

	config := quietConfig(t)
	lockTo(t, config.ProfileDir, 1)

	if pid, held := holder(config.ProfileDir); held != noHolder || pid != 0 {
		t.Errorf("pid 1 taken for the holder: %d %v", pid, held)
	}

	if state := probePort(config); DecidePort(state) != Launch {
		t.Errorf("decided %v on %+v, want Launch", DecidePort(state), state)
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

	profile := "/Users/me/.product/sessions/a/chrome-profile"
	for _, test := range []struct {
		args []string
		want bool
	}{
		{[]string{"/Applications/Google Chrome.app/Contents/MacOS/Google Chrome", "--remote-debugging-port=9333", "--user-data-dir=" + profile, "--no-first-run"}, true},
		{[]string{"chrome", "--user-data-dir=" + profile}, true},
		{[]string{"chrome", "--user-data-dir=" + profile + "-old", "--no-first-run"}, false},
		{[]string{"chrome", "--user-data-dir=" + profile + "2"}, false},
		{[]string{"chrome", "--user-data-dir=" + profile + " 2"}, false}, // a folder named "chrome-profile 2"
		{[]string{"chrome", "--user-data-dir=/tmp/other"}, false},
		{[]string{"vim", "--user-data-dir=" + profile + ".txt"}, false},
		{[]string{"vim", "notes.txt"}, false},
	} {
		if got := ownsProfile(test.args, profile); got != test.want {
			t.Errorf("%q: %v, want %v", test.args, got, test.want)
		}
	}
}

func TestIsHelper(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		args []string
		want bool
	}{
		{[]string{"chrome", "--type=renderer", "--user-data-dir=/p"}, true},
		{[]string{"chrome", "--user-data-dir=/p"}, false},
		{[]string{"chrome", "--user-data-dir=/p/--type=x"}, false},
		{[]string{"chrome", "--typed"}, false},
	} {
		if got := isHelper(test.args); got != test.want {
			t.Errorf("isHelper(%q) = %v", test.args, got)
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

	checks := 0
	if !waitFor(time.Hour, func() bool { checks++; return true }) || checks != 1 {
		t.Errorf("a condition that holds: checked %d times", checks)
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

	profile := quietConfig(t).ProfileDir
	helper := fakeProcess(t, profile, "--type=renderer")
	fakeProcess(t, profile+" 2", "--type=renderer")
	waiting(t, ":", "--type=renderer", "--user-data-dir="+profile+"/inner")

	if got := helpersOn(profile); !slices.Equal(got, []int{helper.Process.Pid}) {
		t.Fatalf("helpers on the profile: %v, want only %d", got, helper.Process.Pid)
	}

	if browserOn(profile) || exited(0, profile) {
		t.Error("a helper alone counts as the browser, or as nothing")
	}

	browser := fakeProcess(t, profile)
	if !browserOn(profile) || exited(browser.Process.Pid, profile) {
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

	config := quietConfig(t)
	if err := endHelpers(config); err != nil {
		t.Fatalf("nothing on the profile: %v", err)
	}

	helper := fakeProcess(t, config.ProfileDir, "--type=renderer")

	browser := fakeProcess(t, config.ProfileDir)
	if err := endHelpers(config); err != nil || !alive(t, helper.Process.Pid) {
		t.Fatalf("with the browser on the profile: %v", err)
	}

	browser.Process.Kill()

	if !waitFor(2*time.Second, func() bool { return !browserOn(config.ProfileDir) }) {
		t.Fatal("the browser did not end")
	}

	if err := endHelpers(config); err != nil || alive(t, helper.Process.Pid) {
		t.Errorf("left helper: %v", err)
	}
}
