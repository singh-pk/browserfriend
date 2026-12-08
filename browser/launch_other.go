//go:build !darwin

package browser

import "time"

// launch starts the browser directly; with --no-startup-window it opens no window of its own, and its
// windows are opened without focus.
func launch(executable, _ string, args []string, wait time.Duration) (webSocket, failure string) {
	return launchDirect(executable, args, wait)
}
