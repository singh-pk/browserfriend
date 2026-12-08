//go:build !darwin && !linux && !windows

package proc

import "errors"

// Args is not available here.
func Args(int) ([]string, bool, error) {
	return nil, false, errors.New("no process lookup on this system")
}

func candidates(string) []int { return nil }
