//go:build !windows

package browser

import (
	"fmt"
	"syscall"
	"time"

	"github.com/singh-pk/browserfriend/internal/proc"
)

// stopProcess ends a browser that holds the profile but does not answer: politely first (Chrome closes
// cleanly on SIGTERM; SIGCONT wakes one that was stopped, and a hung one can take seconds), then for
// good, then any of its helpers still on the profile (they can outlive a killed browser). It returns
// once the process and its helpers have gone.
func stopProcess(config Config, pid int) error {
	profile := config.ProfileDir
	// browserGone: the process has ended, or its pid now belongs to a process on another profile.
	browserGone := func() bool {
		args, alive, err := proc.Args(pid)
		return err == nil && (!alive || !ownsProfile(args, profile))
	}

	syscall.Kill(pid, syscall.SIGTERM)
	syscall.Kill(pid, syscall.SIGCONT)

	if !waitFor(10*time.Second, browserGone) {
		kill(pid)

		if !waitFor(3*time.Second, browserGone) {
			return fmt.Errorf("%s does not answer and would not close: quit it and try again", browserTitle)
		}
	}

	if waitFor(3*time.Second, func() bool { return exited(pid, profile) }) {
		return nil
	}

	return endHelpers(config)
}

// kill ends the process pid at once.
func kill(pid int) { syscall.Kill(pid, syscall.SIGKILL) }
