package humanize

import (
	"math"
	"math/rand/v2"
)

// seeded is a Source that repeats its sequence for the same seed.
func seeded(seed1, seed2 uint64) Source {
	generator := rand.New(rand.NewPCG(seed1, seed2))
	return Source{generator.Float64, generator.NormFloat64, generator.ExpFloat64}
}

// stats are the mean, standard deviation and skewness of values.
func stats(values []float64) (mean, deviation, skewness float64) {
	for _, value := range values {
		mean += value
	}

	mean /= float64(len(values))

	var variance, thirdMoment float64

	for _, value := range values {
		difference := value - mean
		variance += difference * difference
		thirdMoment += difference * difference * difference
	}

	variance /= float64(len(values))
	thirdMoment /= float64(len(values))

	return mean, math.Sqrt(variance), thirdMoment / math.Pow(variance, 1.5)
}
