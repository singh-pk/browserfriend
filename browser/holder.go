package browser

import (
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/singh-pk/browserfriend/chromeproc"
)

// holderState is what holds a session's profile.
type holderState int

const (
	noHolder      holderState = iota // no live process holds the profile
	ourHolder                        // a live browser started on this profile holds it
	unknownHolder                    // something holds it that cannot be checked (Windows, or no process table)
)

// lockPID reads Chrome's SingletonLock in dir: a link to "host-pid" that Chrome keeps while it runs. It
// reports false when there is none. The host name is not compared: macOS changes it with the network,
// so a browser started before the change holds a lock naming the old one. holder accepts the pid only
// when that process runs here on exactly this profile, which a process on another computer never does.
func lockPID(dir string) (int, bool) {
	target, ok := lockTarget(dir)
	if !ok {
		return 0, false
	}
	return lockTargetPID(target)
}

// lockTarget is where the SingletonLock in dir links to; false when there is no lock.
func lockTarget(dir string) (string, bool) {
	target, err := os.Readlink(filepath.Join(dir, "SingletonLock"))
	return target, err == nil
}

// lockTargetPID is the pid at the end of a SingletonLock's "host-pid"; false when it has none.
func lockTargetPID(target string) (int, bool) {
	i := strings.LastIndex(target, "-")
	if i < 0 {
		return 0, false
	}
	pid, err := strconv.Atoi(target[i+1:])
	if err != nil || pid <= 0 {
		return 0, false
	}
	return pid, true
}

// ownsProfile reports whether a process's arguments start a browser on the profile in dir, and not on
// one whose path only begins the same ("acct" is not "acct 2").
func ownsProfile(args []string, dir string) bool {
	return chromeproc.HasArg(args, "--user-data-dir="+dir)
}

// isHelper reports whether a Chrome process's arguments start a helper (renderer, GPU, utility...)
// rather than the browser itself.
func isHelper(args []string) bool {
	return slices.ContainsFunc(args, func(a string) bool { return strings.HasPrefix(a, "--type=") })
}

// stoppable reports whether pid may be signalled as a hung browser: kill(0) or kill(-1) would signal
// the engine's own process group, or every process of the person's, and the engine never stops itself.
func stoppable(pid int) bool { return pid > 0 && pid != os.Getpid() }

// lockfileHeld: Chrome on Windows keeps a lockfile in the profile that cannot be removed while it runs
// (macOS and Linux have none).
func lockfileHeld(dir string) bool {
	lock := filepath.Join(dir, "lockfile")
	if _, err := os.Stat(lock); err != nil {
		return false
	}
	return os.Remove(lock) != nil
}

// waitFor checks cond every 100 ms until it holds or d has passed.
func waitFor(d time.Duration, cond func() bool) bool {
	for deadline := time.Now().Add(d); ; time.Sleep(100 * time.Millisecond) {
		if cond() {
			return true
		}
		if time.Now().After(deadline) {
			return false
		}
	}
}

// holder says which process holds the profile in dir. The pid in Chrome's lock counts as ours only when
// that process is alive and was started with this profile, so a pid the system has since given to
// another program is never taken for the browser.
func holder(dir string) (int, holderState) { return holderWith(dir, chromeproc.Args) }

// holderWith is holder with the process lookup given (tests make it fail).
func holderWith(dir string, processArgs func(int) ([]string, bool, error)) (int, holderState) {
	pid, ok := lockPID(dir)
	if !ok {
		if lockfileHeld(dir) {
			return 0, unknownHolder
		}
		return 0, noHolder
	}
	args, alive, err := processArgs(pid)
	switch {
	case err != nil:
		return 0, unknownHolder
	case !alive || !ownsProfile(args, dir):
		return 0, noHolder // a lock left by a browser that is gone: Chrome clears it itself
	}
	return pid, ourHolder
}
