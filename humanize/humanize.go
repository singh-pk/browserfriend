// Package humanize draws the timing of a person typing and pausing: how long each key is held, the gap
// to the next key (Typist), and the pauses between actions (Span). It only computes durations; the
// caller waits them out. The characters typed are never changed (no typos, no corrections).
package humanize

import (
	"math"
	"math/rand/v2"
	"time"
)

// Source is the randomness a draw needs: Seeded for a reproducible one, Global for the shared one.
type Source struct {
	float, norm, exp func() float64
}

// Seeded is a Source that repeats its sequence for the same seed.
func Seeded(seed1, seed2 uint64) Source {
	r := rand.New(rand.NewPCG(seed1, seed2))
	return Source{r.Float64, r.NormFloat64, r.ExpFloat64}
}

// Global draws from math/rand/v2's shared generator, safe from any goroutine. It is a function, not a
// variable, so nothing can swap the process's randomness.
func Global() Source { return Source{rand.Float64, rand.NormFloat64, rand.ExpFloat64} }

// Range is a span of milliseconds, low and high.
type Range [2]float64

// Milliseconds is n milliseconds.
func Milliseconds(n float64) time.Duration { return time.Duration(n * float64(time.Millisecond)) }

// Span draws a pause meant to fall mostly between lo and hi: log-normal with its median at their
// geometric mean and about 90% of draws inside, right-skewed, never below lo/2 or above hi*2.
func Span(src Source, r Range) time.Duration {
	lo, hi := Milliseconds(r[0]), Milliseconds(r[1])
	if hi <= lo {
		return lo
	}
	median := math.Sqrt(float64(lo) * float64(hi))
	sigma := math.Log(float64(hi)/float64(lo)) / (2 * 1.645) // ±1.645σ holds 90% of a normal
	return clamp(logNormal(src, time.Duration(median), sigma), lo/2, hi*2)
}

// logNormal draws a log-normal duration with the given median and log-space spread.
func logNormal(src Source, median time.Duration, sigma float64) time.Duration {
	return time.Duration(float64(median) * math.Exp(sigma*src.norm()))
}

func clamp(d, lo, hi time.Duration) time.Duration {
	return max(lo, min(hi, d))
}
