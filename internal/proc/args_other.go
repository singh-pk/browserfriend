//go:build !darwin && !linux && !windows

package proc

// Args is not available here.
func Args(int) ([]string, bool, error) { return nil, false, ErrNoLookup }

func candidates(string) []int { return nil }
