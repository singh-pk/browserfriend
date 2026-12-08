package browser

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/singh-pk/browserfriend/internal/proc"
)

// holderState is what holds a session's profile.
type holderState int

const (
	noHolder      holderState = iota // no live process holds the profile
	ourHolder                        // a live browser started on this profile holds it
	unknownHolder                    // something holds it that cannot be checked (Windows, or no process table)
)

// lockPID reads Chrome's SingletonLock in the profile folder: a link to "host-pid" that Chrome keeps
// while it runs. It reports false when there is none. The host name is not compared: macOS changes it
// with the network, so a browser started before the change holds a lock naming the old one. holder
// accepts the pid only when that process runs here on exactly this profile, which a process on another
// computer never does.
func lockPID(profile string) (int, bool) {
	target, ok := lockTarget(profile)
	if !ok {
		return 0, false
	}

	return lockTargetPID(target)
}

// lockTarget is where the SingletonLock in the profile folder links to; false when there is no lock.
func lockTarget(profile string) (string, bool) {
	target, err := os.Readlink(filepath.Join(profile, "SingletonLock"))
	return target, err == nil
}

// lockTargetPID is the pid at the end of a SingletonLock's "host-pid"; false when it has none.
func lockTargetPID(target string) (int, bool) {
	index := strings.LastIndex(target, "-")
	if index < 0 {
		return 0, false
	}

	pid, err := strconv.Atoi(target[index+1:])
	if err != nil || pid <= 0 {
		return 0, false
	}

	return pid, true
}

// ownsProfile reports whether a process's arguments start a browser on the profile folder, and not on
// one whose path only begins the same ("acct" is not "acct 2").
func ownsProfile(args []string, profile string) bool {
	return proc.HasArg(args, "--user-data-dir="+profile)
}

// isHelper reports whether a Chrome process's arguments start a helper (renderer, GPU, utility...)
// rather than the browser itself.
func isHelper(args []string) bool {
	return slices.ContainsFunc(args, func(arg string) bool { return strings.HasPrefix(arg, "--type=") })
}

// stoppable reports whether pid may be signalled as a hung browser: kill(0) or kill(-1) would signal
// this process's own group, or every process of the person's, and this process never stops itself.
func stoppable(pid int) bool { return pid > 0 && pid != os.Getpid() }

// lockfileHeld: Chrome on Windows keeps a lockfile in the profile that cannot be removed while it runs
// (macOS and Linux have none).
func lockfileHeld(profile string) bool {
	lock := filepath.Join(profile, "lockfile")
	if _, err := os.Stat(lock); err != nil {
		return false
	}

	return os.Remove(lock) != nil
}

// waitFor checks condition every 100 ms until it holds or timeout has passed.
func waitFor(timeout time.Duration, condition func() bool) bool {
	for deadline := time.Now().Add(timeout); ; time.Sleep(100 * time.Millisecond) {
		if condition() {
			return true
		}

		if time.Now().After(deadline) {
			return false
		}
	}
}

// holder says which process holds the profile folder. The pid in Chrome's lock counts as ours only when
// that process is alive and was started with this profile, so a pid the system has since given to
// another program is never taken for the browser.
func holder(profile string) (int, holderState) { return holderWith(profile, proc.Args) }

// holderWith is holder with the process lookup given (tests make it fail).
func holderWith(profile string, processArgs func(int) ([]string, bool, error)) (int, holderState) {
	pid, ok := lockPID(profile)
	if !ok {
		if lockfileHeld(profile) {
			return 0, unknownHolder
		}

		return 0, noHolder
	}

	args, alive, err := processArgs(pid)
	switch {
	case err != nil:
		return 0, unknownHolder
	case !alive || !ownsProfile(args, profile):
		return 0, noHolder // a lock left by a browser that is gone: Chrome clears it itself
	}

	return pid, ourHolder
}

// exited reports whether the browser process pid (0: unknown) has ended, and every helper on the profile
// folder with it.
func exited(pid int, profile string) bool {
	if pid > 0 {
		if _, alive, err := proc.Args(pid); err != nil || alive {
			return false
		}
	}

	return len(proc.On(profile)) == 0
}

// endHelpers ends the helpers a browser that is gone left on the profile. While a browser process is
// on the profile (one starting, before it takes the lock, with its first helpers) nothing is ended.
func endHelpers(config Config) error {
	profile := config.ProfileDir
	if len(helpersOn(profile)) == 0 || browserOn(profile) {
		return nil
	}

	killHelpers(profile)

	if waitFor(5*time.Second, func() bool { return len(helpersOn(profile)) == 0 }) {
		return nil
	}

	return errors.New(config.title() + " left processes on its profile that would not end: restart the computer if it will not start")
}

// killHelpers ends the helpers on the profile folder.
func killHelpers(profile string) {
	for _, pid := range helpersOn(profile) {
		if stoppable(pid) {
			kill(pid)
		}
	}
}

// helpersOn lists the helper processes (renderers, GPU, utilities: started with --type=) of a browser
// on exactly the profile folder (proc.On also lists processes on folders inside it).
func helpersOn(profile string) []int {
	var pids []int

	for _, pid := range proc.On(profile) {
		if args, alive, err := proc.Args(pid); err == nil && alive && isHelper(args) && ownsProfile(args, profile) {
			pids = append(pids, pid)
		}
	}

	return pids
}

// browserOn reports whether a browser process (not a helper) runs on exactly the profile folder.
func browserOn(profile string) bool {
	for _, pid := range proc.On(profile) {
		if args, alive, err := proc.Args(pid); err == nil && alive && !isHelper(args) && ownsProfile(args, profile) {
			return true
		}
	}

	return false
}
