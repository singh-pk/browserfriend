//go:build !darwin

package browserfriend

// Elsewhere the front app is not watched.
var (
	frontApp     = func() int { return 0 }
	bringForward = func(int) {}
)
