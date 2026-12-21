//go:build !darwin

package browserfriend

import "time"

// Elsewhere the front app is not watched.
var (
	frontApp     = func() int { return 0 }
	bringForward = func(int) {}
	sinceInput   = func() time.Duration { return longAgo }
)
