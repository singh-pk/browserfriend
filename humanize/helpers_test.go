package humanize

import "math"

// stats are the mean, standard deviation and skewness of xs.
func stats(xs []float64) (mean, sd, skew float64) {
	for _, x := range xs {
		mean += x
	}
	mean /= float64(len(xs))
	var m2, m3 float64
	for _, x := range xs {
		d := x - mean
		m2 += d * d
		m3 += d * d * d
	}
	m2 /= float64(len(xs))
	m3 /= float64(len(xs))
	return mean, math.Sqrt(m2), m3 / math.Pow(m2, 1.5)
}
