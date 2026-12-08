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
	float, normal, exponential func() float64
}

// Seeded is a Source that repeats its sequence for the same seed.
func Seeded(seed1, seed2 uint64) Source {
	generator := rand.New(rand.NewPCG(seed1, seed2))
	return Source{generator.Float64, generator.NormFloat64, generator.ExpFloat64}
}

// Global draws from math/rand/v2's shared generator, safe from any goroutine. It is a function, not a
// variable, so nothing can swap the process's randomness.
func Global() Source { return Source{rand.Float64, rand.NormFloat64, rand.ExpFloat64} }

// Range is a span of milliseconds, low and high.
type Range [2]float64

// Milliseconds is n milliseconds.
func Milliseconds(n float64) time.Duration { return time.Duration(n * float64(time.Millisecond)) }

// Span draws a pause meant to fall mostly between low and high: log-normal with its median at their
// geometric mean and about 90% of draws inside, right-skewed, never below low/2 or above high*2.
func Span(source Source, bounds Range) time.Duration {
	low, high := Milliseconds(bounds[0]), Milliseconds(bounds[1])
	if high <= low {
		return low
	}

	median := math.Sqrt(float64(low) * float64(high))
	sigma := math.Log(float64(high)/float64(low)) / (2 * 1.645) // ±1.645σ holds 90% of a normal

	return clamp(logNormal(source, time.Duration(median), sigma), low/2, high*2)
}

// logNormal draws a log-normal duration with the given median and log-space spread.
func logNormal(source Source, median time.Duration, sigma float64) time.Duration {
	return time.Duration(float64(median) * math.Exp(sigma*source.normal()))
}

func clamp(duration, low, high time.Duration) time.Duration {
	return max(low, min(high, duration))
}
