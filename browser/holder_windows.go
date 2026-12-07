//go:build windows

package browser

import "errors"

// exited is true on Windows: Chrome's lockfile (ProfileInUse) is held until the browser and its helpers
// have ended.
func exited(int, string) bool { return true }

// stopProcess is never called on Windows (holder never reports ourHolder there).
func stopProcess(c Config, _ int) error {
	return errors.New(c.title() + " does not answer: quit it and try again")
}

// endHelpers has nothing to do on Windows: chromeproc.On lists nothing there, and the lockfile is held
// until every helper has ended.
func endHelpers(Config) error { return nil }
