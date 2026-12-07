//go:build !windows

package browser

import (
	"errors"
	"fmt"
	"syscall"
	"time"

	"github.com/singh-pk/browserfriend/chromeproc"
)

// exited reports whether the browser process pid (0: unknown) has ended, and every helper on the profile
// folder dir with it.
func exited(pid int, dir string) bool {
	if pid > 0 {
		if _, alive, err := chromeproc.Args(pid); err != nil || alive {
			return false
		}
	}
	return len(chromeproc.On(dir)) == 0
}

// stopProcess ends a browser that holds the profile but does not answer: politely first (Chrome closes
// cleanly on SIGTERM; SIGCONT wakes one that was stopped, and a hung one can take seconds), then for
// good, then any of its helpers still on the profile (they can outlive a killed browser). It returns
// once the process and its helpers have gone.
func stopProcess(c Config, pid int) error {
	if !stoppable(pid) {
		return fmt.Errorf("%s does not answer, and its process (%d) cannot be stopped: quit it and try again", c.title(), pid)
	}
	dir := c.ProfileDir
	// browserGone: the process has ended, or its pid now belongs to a process on another profile.
	browserGone := func() bool {
		args, alive, err := chromeproc.Args(pid)
		return err == nil && (!alive || !ownsProfile(args, dir))
	}
	syscall.Kill(pid, syscall.SIGTERM)
	syscall.Kill(pid, syscall.SIGCONT)
	if !waitFor(10*time.Second, browserGone) {
		syscall.Kill(pid, syscall.SIGKILL)
		if !waitFor(3*time.Second, browserGone) {
			return errors.New(c.title() + " does not answer and would not close: quit it and try again")
		}
	}
	if waitFor(3*time.Second, func() bool { return exited(pid, dir) }) {
		return nil
	}
	return endHelpers(c)
}

// endHelpers ends the helpers a browser that is gone left on the profile. While a browser process is
// on the profile (one starting, before it takes the lock, with its first helpers) nothing is ended.
func endHelpers(c Config) error {
	dir := c.ProfileDir
	if len(helpersOn(dir)) == 0 || browserOn(dir) {
		return nil
	}
	killHelpers(dir)
	if waitFor(5*time.Second, func() bool { return len(helpersOn(dir)) == 0 }) {
		return nil
	}
	return errors.New(c.title() + " left processes on its profile that would not end: restart the computer if it will not start")
}

// killHelpers ends the helpers on the profile in dir.
func killHelpers(dir string) {
	for _, p := range helpersOn(dir) {
		if stoppable(p) {
			syscall.Kill(p, syscall.SIGKILL)
		}
	}
}

// helpersOn lists the helper processes (renderers, GPU, utilities: started with --type=) of a browser
// on exactly the profile in dir (chromeproc.On also lists processes on folders inside it).
func helpersOn(dir string) []int {
	var pids []int
	for _, p := range chromeproc.On(dir) {
		if args, alive, err := chromeproc.Args(p); err == nil && alive && isHelper(args) && ownsProfile(args, dir) {
			pids = append(pids, p)
		}
	}
	return pids
}

// browserOn reports whether a browser process (not a helper) runs on exactly the profile in dir.
func browserOn(dir string) bool {
	for _, p := range chromeproc.On(dir) {
		if args, alive, err := chromeproc.Args(p); err == nil && alive && !isHelper(args) && ownsProfile(args, dir) {
			return true
		}
	}
	return false
}
