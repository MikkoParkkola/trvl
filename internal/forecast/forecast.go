// Package forecast buckets observed prices into a small histogram for the
// `trvl forecast` price-position view. The price-drop probability it once
// printed was removed (MIK-9358): stored history is too short and gappy to
// back one, see MIK-10965.
package forecast

// Curve is a small histogram of the empirical price distribution that
// `trvl forecast` can render. Buckets are even-width over the observed
// [min,max] range. Pure data; rendering lives in the CLI layer.
type Curve struct {
	Min, Max  float64
	Buckets   []int
	Threshold float64 // currentPrice plotted against the curve.
}

// HistogramOf produces a fixed-bucket histogram of `samples` for the
// CLI curve renderer. Returns Buckets nil when len(samples) is 0 so
// callers can short-circuit "no data" cases without inspecting fields.
// buckets must be >= 2 — values below 2 are clamped to 2 because a
// single bucket has no shape information.
func HistogramOf(samples []float64, buckets int, threshold float64) Curve {
	if buckets < 2 {
		buckets = 2
	}
	if len(samples) == 0 {
		return Curve{Threshold: threshold}
	}
	min, max := samples[0], samples[0]
	for _, s := range samples[1:] {
		if s < min {
			min = s
		}
		if s > max {
			max = s
		}
	}
	if max <= min {
		// Degenerate distribution — every observation at the same price.
		// Single-bucket histogram still holds N, lets callers render
		// "100% of samples at X" without dividing by zero.
		return Curve{Min: min, Max: max, Buckets: []int{len(samples)}, Threshold: threshold}
	}
	width := (max - min) / float64(buckets)
	out := Curve{Min: min, Max: max, Buckets: make([]int, buckets), Threshold: threshold}
	for _, s := range samples {
		idx := int((s - min) / width)
		if idx >= buckets {
			idx = buckets - 1
		}
		if idx < 0 {
			idx = 0
		}
		out.Buckets[idx]++
	}
	return out
}
