package clock

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestTimes(t *testing.T) {
	t.Parallel()
	ts := time.Date(2026, 3, 4, 5, 6, 7, 8_000_000, time.FixedZone("x", 3600))
	if ISO(ts) != "2026-03-04T04:06:07.008Z" {
		t.Errorf("ISO = %s", ISO(ts))
	}
	for _, s := range []string{"2026-03-04T04:06:07.008Z", "2026-03-04T04:06:07Z", "2026-03-04T05:06:07+01:00"} {
		got, ok := Parse(s)
		if !ok || !got.Equal(time.Date(2026, 3, 4, 4, 6, 7, 0, time.UTC).Add(got.Sub(got.Truncate(time.Second)))) {
			t.Errorf("Parse(%q) = %v %v", s, got, ok)
		}
	}
	if d, ok := Parse("2026-03-04"); !ok || !d.Equal(time.Date(2026, 3, 4, 0, 0, 0, 0, time.UTC)) {
		t.Errorf("date only is UTC midnight: %v", d)
	}
	if l, ok := Parse("2026-03-04T10:00"); !ok || l.Location() != time.Local {
		t.Errorf("no zone is local: %v", l)
	}
	if _, ok := Parse("yesterday"); ok {
		t.Error("ParseTime accepted junk")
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

func TestHM(t *testing.T) {
	t.Parallel()
	for in, want := range map[string][2]int{"07:30": {7, 30}, "23:05": {23, 5}, "9": {9, 0}, "": {0, 0}, "x:15": {0, 15}} {
		if h, m := HM(in); h != want[0] || m != want[1] {
			t.Errorf("HM(%q) = %d, %d; want %v", in, h, m, want)
		}
	}
}

// A test clock offset is days or a duration; anything else is no offset.
func TestOffset(t *testing.T) {
	t.Parallel()
	for v, want := range map[string]time.Duration{"": 0, "46d": 46 * 24 * time.Hour, "-2h": -2 * time.Hour, "junk": 0, "xd": 0} {
		if got := Offset(v); got != want {
			t.Errorf("Offset(%q) = %v, want %v", v, got, want)
		}
	}
}
