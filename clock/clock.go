// Package clock formats and parses the engine's times. It holds no clock: whoever records or decides
// by date takes `now` from its caller, and only entry points read the wall clock.
package clock

import (
	"context"
	"strconv"
	"strings"
	"time"
)

// Sleep waits d or until ctx is done (then it returns ctx's error).
func Sleep(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// ISOFormat matches JavaScript's Date.prototype.toISOString.
const ISOFormat = "2006-01-02T15:04:05.000Z"

// ISO formats t like Date.toISOString (UTC, millisecond precision).
func ISO(t time.Time) string {
	return t.UTC().Format(ISOFormat)
}

// HM reads an "HH:MM" clock time as hours and minutes; a missing or unreadable part is 0.
func HM(hhmm string) (h, m int) {
	hs, ms, _ := strings.Cut(hhmm, ":")
	h, _ = strconv.Atoi(hs)
	m, _ = strconv.Atoi(ms)
	return h, m
}

// Parse accepts the date strings `new Date(str)` accepts in practice: RFC 3339 with or without
// fractional seconds, a date-only string (UTC midnight), and a local date-time without a zone.
func Parse(s string) (time.Time, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return time.Time{}, false
	}
	for _, f := range []string{time.RFC3339Nano, "2006-01-02T15:04:05.999999999Z0700", "2006-01-02 15:04:05.999999999Z07:00", "2006-01-02 15:04:05Z07:00", time.RFC1123Z, time.RFC1123} {
		if t, err := time.Parse(f, s); err == nil {
			return t, true
		}
	}
	if t, err := time.Parse(time.DateOnly, s); err == nil {
		return t, true
	}
	for _, f := range []string{"2006-01-02T15:04:05.999999999", "2006-01-02T15:04", "2006-01-02 15:04:05", "2006-01-02 15:04"} {
		if t, err := time.ParseInLocation(f, s, time.Local); err == nil {
			return t, true
		}
	}
	return time.Time{}, false
}

// Offset reads a test clock offset (the product's test switch): a Go duration, or whole days like
// "46d". Anything unreadable is no offset. A test build's entry point adds it to the wall clock, to test
// what happens later (a renewal, a grace period) without waiting.
func Offset(v string) time.Duration {
	if v == "" {
		return 0
	}
	if days, ok := strings.CutSuffix(v, "d"); ok {
		if n, err := strconv.Atoi(days); err == nil {
			return time.Duration(n) * 24 * time.Hour
		}
		return 0
	}
	d, _ := time.ParseDuration(v)
	return d
}
