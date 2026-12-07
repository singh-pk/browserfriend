//go:build !darwin

package browser

import "time"

// launchInBackground is macOS only (appBundle is "" elsewhere).
func launchInBackground(bundle string, args []string, wait time.Duration) (string, string) {
	return launchDirect(bundle, args, wait)
}
