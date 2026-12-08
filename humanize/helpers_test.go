package humanize

import "math"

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
