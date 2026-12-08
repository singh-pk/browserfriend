package humanize

import (
	"testing"
	"time"
)

// About 90% of Span's draws fall inside the range, the rest skewed long, never past half or double it.
func TestSpan(t *testing.T) {
	t.Parallel()

	source := Seeded(1, 2)
	low, high := 300*time.Millisecond, 1100*time.Millisecond

	var draws []float64

	inside := 0

	for range 5000 {
		duration := Span(source, Range{300, 1100})
		if duration < low/2 || duration > high*2 {
			t.Fatalf("Span %v outside %v..%v", duration, low/2, high*2)
		}

		if duration >= low && duration <= high {
			inside++
		}

		draws = append(draws, float64(duration))
	}

	_, _, skewness := stats(draws)
	if inside < 4300 || inside > 4700 || skewness <= 0 {
		t.Errorf("%d of 5000 inside %v..%v, skew %.2f; want about 90%%, right-skewed", inside, low, high, skewness)
	}
}

// A range with no width is its low end, with no draw.
func TestSpanEmptyRange(t *testing.T) {
	t.Parallel()

	for _, bounds := range []Range{{500, 500}, {500, 200}} {
		if duration := Span(Seeded(1, 2), bounds); duration != Milliseconds(bounds[0]) {
			t.Errorf("Span(%v) = %v, want %v", bounds, duration, Milliseconds(bounds[0]))
		}
	}
}

// The shared generator draws as a seeded one does, and differently each time.
func TestGlobal(t *testing.T) {
	t.Parallel()

	seen := map[time.Duration]bool{}

	for range 100 {
		duration := Span(Global(), Range{100, 900})
		if duration < 50*time.Millisecond || duration > 1800*time.Millisecond {
			t.Fatalf("Span %v outside 50ms..1.8s", duration)
		}

		seen[duration] = true
	}

	if len(seen) < 90 {
		t.Errorf("only %d different draws of 100", len(seen))
	}
}

func TestMilliseconds(t *testing.T) {
	t.Parallel()

	if got := Milliseconds(1.5); got != 1500*time.Microsecond {
		t.Errorf("Milliseconds(1.5) = %v", got)
	}
}
