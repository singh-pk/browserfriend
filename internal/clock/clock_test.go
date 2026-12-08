package clock

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestSleepWaits(t *testing.T) {
	t.Parallel()

	start := time.Now()

	if err := Sleep(context.Background(), 20*time.Millisecond); err != nil {
		t.Errorf("Sleep = %v", err)
	}

	if took := time.Since(start); took < 20*time.Millisecond {
		t.Errorf("Sleep returned after %v", took)
	}
}

func TestSleepReturnsOnCancel(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	if err := Sleep(ctx, time.Hour); !errors.Is(err, context.Canceled) {
		t.Errorf("Sleep after cancel = %v", err)
	}
}
