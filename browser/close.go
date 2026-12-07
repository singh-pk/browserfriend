package browser

import (
	"context"
	"errors"
	"os"
	"syscall"
	"time"

	"github.com/singh-pk/browserfriend/clock"
)

// Close shuts the session's browser and waits until it has exited: its port closed, its profile lock
// gone, and the browser process and every helper on the profile ended, so the profile folder can be
// removed. It refuses a browser on the port that the session did not open (see Owned): the person's own
// Chrome, or another session's browser, is never closed. A browser that is not open is already closed.
func Close(c Config) error {
	if err := c.validateUse(); err != nil {
		return err
	}
	defer c.lock().unlock()
	return closeLocked(c)
}

// closeLocked is Close with the session's profile lock already held. A browser that holds the profile
// but does not answer (hung, or stopped) is ended as a process, and so is one that does not close
// within 15 seconds of being asked; helpers left on the profile by a browser that is gone are ended too.
func closeLocked(c Config) error {
	dir := c.ProfileDir
	if !IsRunning(c).Running {
		if pid, st := holder(dir); st == ourHolder {
			return stopProcess(c, pid)
		}
		if ProfileInUse(dir) { // held, but not by a process checked to run on it (Windows, no process table)
			return errors.New(c.name() + " does not answer: quit it and try again")
		}
		return endHelpers(c)
	}
	if err := CheckOwned(c); err != nil {
		return err
	}
	pid := browserPID(WSURL(c)) // asked first: Chrome frees its port and lock a moment before it exits
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if askToClose(ctx, WSURL(c)) {
		for {
			if !IsRunning(c).Running && !ProfileInUse(dir) && exited(pid, dir) {
				return nil
			}
			if clock.Sleep(ctx, 250*time.Millisecond) != nil {
				break
			}
		}
	}
	if hp, st := holder(dir); st == ourHolder {
		return stopProcess(c, hp)
	}
	if !IsRunning(c).Running && !ProfileInUse(dir) {
		return endHelpers(c)
	}
	return errors.New(c.name() + " did not close: close its window and try again")
}

// ProfileInUse reports whether a running browser holds the profile in dir. Chrome on macOS and Linux
// keeps a SingletonLock link there naming its host and process while it runs, and removes it on exit; a
// link left by a crash names a process that is gone. Windows keeps a lockfile that cannot be removed
// while the browser runs.
func ProfileInUse(dir string) bool {
	if target, ok := lockTarget(dir); ok {
		pid, ok := lockTargetPID(target)
		if !ok {
			return true // unreadable: assume in use
		}
		proc, err := os.FindProcess(pid)
		return err == nil && proc.Signal(syscall.Signal(0)) == nil
	}
	return lockfileHeld(dir)
}
