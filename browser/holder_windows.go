//go:build windows

package browser

import (
	"fmt"
	"os"
)

// stopProcess is never called on Windows (holder never reports ourHolder there: Chrome keeps no
// SingletonLock naming its process).
func stopProcess(Config, int) error {
	return fmt.Errorf("%s does not answer: quit it and try again", browserTitle)
}

// kill ends the process pid at once.
func kill(pid int) {
	if process, err := os.FindProcess(pid); err == nil {
		process.Kill()
	}
}
