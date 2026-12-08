package humanize

import (
	"testing"
	"time"
)

// About 90% of Span's draws fall inside the range, the rest skewed long, never past half or double it.
func TestSpan(t *testing.T) {
	t.Parallel()
	src := Seeded(1, 2)
	lo, hi := 300*time.Millisecond, 1100*time.Millisecond
	var xs []float64
	in := 0
	for range 5000 {
		d := Span(src, Range{300, 1100})
		if d < lo/2 || d > hi*2 {
			t.Fatalf("Span %v outside %v..%v", d, lo/2, hi*2)
		}
		if d >= lo && d <= hi {
			in++
		}
		xs = append(xs, float64(d))
	}
	_, _, skew := stats(xs)
	if in < 4300 || in > 4700 || skew <= 0 {
		t.Errorf("%d of 5000 inside %v..%v, skew %.2f; want about 90%%, right-skewed", in, lo, hi, skew)
	}
}

// A range with no width is its low end, with no draw.
func TestSpanEmptyRange(t *testing.T) {
	t.Parallel()
	for _, r := range []Range{{500, 500}, {500, 200}} {
		if d := Span(Seeded(1, 2), r); d != Milliseconds(r[0]) {
			t.Errorf("Span(%v) = %v, want %v", r, d, Milliseconds(r[0]))
		}
	}
}

// The shared generator draws as a seeded one does, and differently each time.
func TestGlobal(t *testing.T) {
	t.Parallel()
	seen := map[time.Duration]bool{}
	for range 100 {
		d := Span(Global(), Range{100, 900})
		if d < 50*time.Millisecond || d > 1800*time.Millisecond {
			t.Fatalf("Span %v outside 50ms..1.8s", d)
		}
		seen[d] = true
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
