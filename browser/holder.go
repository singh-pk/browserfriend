package browser

import (
	"fmt"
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

// lockTarget is where Chrome's SingletonLock in the profile folder links to: "host-pid", kept while
// Chrome runs; "" when there is no lock.
func lockTarget(profile string) string {
	target, _ := os.Readlink(filepath.Join(profile, "SingletonLock"))
	return target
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
	return slices.Contains(args, "--user-data-dir="+profile)
}

// isHelper reports whether a Chrome process's arguments start a helper (renderer, GPU, utility...)
// rather than the browser itself.
func isHelper(args []string) bool {
	return slices.ContainsFunc(args, func(arg string) bool { return strings.HasPrefix(arg, "--type=") })
}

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
// another program is never taken for the browser. The lock's host name is not compared: macOS changes
// it with the network, so a browser started before the change holds a lock naming the old one, and a
// process on another computer never runs here on exactly this profile.
func holder(profile string) (int, holderState) {
	pid, ok := lockTargetPID(lockTarget(profile))
	if !ok {
		if lockfileHeld(profile) {
			return 0, unknownHolder
		}

		return 0, noHolder
	}

	args, alive, err := proc.Args(pid)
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

	browser, helpers := onProfile(profile)
	if len(helpers) == 0 || browser {
		return nil
	}

	for _, pid := range helpers {
		kill(pid)
	}

	if waitFor(5*time.Second, func() bool { _, helpers := onProfile(profile); return len(helpers) == 0 }) {
		return nil
	}

	return fmt.Errorf("%s left processes on its profile that would not end: restart the computer if it will not start", browserTitle)
}

// onProfile reports whether a browser process runs on exactly the profile folder, and lists its helper
// processes there (renderers, GPU, utilities: started with --type=). proc.On also lists processes on
// folders inside it.
func onProfile(profile string) (browser bool, helpers []int) {
	for _, pid := range proc.On(profile) {
		args, alive, err := proc.Args(pid)
		switch {
		case err != nil || !alive || !ownsProfile(args, profile):
		case isHelper(args):
			helpers = append(helpers, pid)
		default:
			browser = true
		}
	}

	return browser, helpers
}
