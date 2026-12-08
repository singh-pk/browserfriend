package browser

import (
	"context"
	"errors"
	"fmt"
	"os"
	"syscall"
	"time"

	"github.com/singh-pk/browserfriend/internal/clock"
)

// Close shuts the session's browser and waits until it has exited: its port closed, its profile lock
// gone, and the browser process and every helper on the profile ended, so the profile folder can be
// removed. It refuses a browser on the port that the session did not open: the person's own Chrome, or
// another session's browser, is never closed. A browser that is not open is already closed. A browser
// that holds the profile but does not answer (hung, or stopped) is ended as a process, and so is one
// that does not close within 15 seconds of being asked; helpers left on the profile by a browser that
// is gone are ended too.
func Close(config Config) error {
	if err := config.validateUse(); err != nil {
		return err
	}
	defer config.lock().unlock()

	profile := config.ProfileDir
	// inUse: a running browser holds the profile. Chrome on macOS and Linux keeps a SingletonLock link
	// there naming its host and process while it runs; a link left by a crash names a process that is
	// gone. Windows keeps a lockfile that cannot be removed while the browser runs.
	inUse := func() bool {
		if target, ok := lockTarget(profile); ok {
			pid, ok := lockTargetPID(target)
			if !ok {
				return true // unreadable: assume in use
			}

			process, err := os.FindProcess(pid)

			return err == nil && process.Signal(syscall.Signal(0)) == nil
		}

		return lockfileHeld(profile)
	}

	running := IsRunning(config)
	if !running.Running {
		if pid, held := holder(profile); held == ourHolder {
			return stopProcess(config, pid)
		}

		if inUse() { // held, but not by a process checked to run on it (Windows, no process table)
			return errors.New(config.name() + " does not answer: quit it and try again")
		}

		return endHelpers(config)
	}

	if running.webSocket == "" || !ownedWebSocket(config, running.webSocket) {
		return fmt.Errorf("the browser on %s is not %s (another Chrome, or this one started by hand). Close it and start %s again", URL(config), config.name(), config.name())
	}

	pid := browserPID(running.webSocket) // asked first: Chrome frees its port and lock a moment before it exits

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	if askToClose(ctx, running.webSocket) {
		for {
			if !IsRunning(config).Running && !inUse() && exited(pid, profile) {
				return nil
			}

			if clock.Sleep(ctx, 250*time.Millisecond) != nil {
				break
			}
		}
	}

	if holderPID, held := holder(profile); held == ourHolder {
		return stopProcess(config, holderPID)
	}

	if !IsRunning(config).Running && !inUse() {
		return endHelpers(config)
	}

	return errors.New(config.name() + " did not close: close its window and try again")
}
