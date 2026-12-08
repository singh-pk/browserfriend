//go:build windows

package browser

import (
	"errors"
	"os"
)

// stopProcess is never called on Windows (holder never reports ourHolder there: Chrome keeps no
// SingletonLock naming its process).
func stopProcess(config Config, _ int) error {
	return errors.New(config.title() + " does not answer: quit it and try again")
}

// kill ends the process pid at once.
func kill(pid int) {
	if process, err := os.FindProcess(pid); err == nil {
		process.Kill()
	}
}
