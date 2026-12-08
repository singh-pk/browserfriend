package cdp

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/singh-pk/browserfriend/humanize"
)

// A connection starts at a person's pace; SetTiming changes it, and the caller's copy stays its own.
func TestTiming(t *testing.T) {
	t.Parallel()

	browser := connect(t, newFake(t, nil))
	if browser.currentTiming() != DefaultTiming {
		t.Errorf("new connection timing %+v", browser.currentTiming())
	}

	timing := Timing{Pace: 0.5, InputAckMs: 100}
	browser.SetTiming(timing)

	timing.Pace = 3
	if got := browser.currentTiming(); got.Pace != 0.5 || got.InputAckMs != 100 {
		t.Errorf("timing %+v", got)
	}
}

// A pause is drawn from its range and scaled by Pace; Pace 0 skips it; a cancelled ctx ends it.
func TestPause(t *testing.T) {
	t.Parallel()

	browser := &Browser{}
	tab := &Tab{browser: browser}
	browser.SetTiming(Timing{Pace: 2})

	start := time.Now()
	if err := tab.pause(context.Background(), humanize.Range{5, 6}); err != nil || time.Since(start) < 5*time.Millisecond {
		t.Errorf("pace 2: %v after %v", err, time.Since(start))
	}

	browser.SetTiming(Timing{})

	start = time.Now()
	if err := tab.pause(context.Background(), humanize.Range{1000, 2000}); err != nil || time.Since(start) > 100*time.Millisecond {
		t.Errorf("pace 0: %v after %v", err, time.Since(start))
	}

	browser.SetTiming(Timing{Pace: 1})

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	if err := tab.pause(ctx, humanize.Range{1000, 2000}); !errors.Is(err, context.Canceled) {
		t.Errorf("cancelled pause: %v", err)
	}

	browser.SetTiming(Timing{})

	if err := tab.wait(ctx, 0); !errors.Is(err, context.Canceled) {
		t.Errorf("a skipped wait still reports the ended ctx: %v", err)
	}
}
