// Package clock holds Sleep, a wait that ends early when its context does.
package clock

import (
	"context"
	"time"
)

// Sleep waits duration or until ctx is done (then it returns ctx's error).
func Sleep(ctx context.Context, duration time.Duration) error {
	timer := time.NewTimer(duration)
	defer timer.Stop()

	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}
