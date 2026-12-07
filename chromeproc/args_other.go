//go:build !darwin && !linux

package chromeproc

// Args is not available here (Windows: Chrome's lockfile tells whether a profile is in use).
func Args(int) ([]string, bool, error) { return nil, false, ErrNoLookup }
