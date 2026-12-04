package forecast

import "testing"

func TestHistogramOf_EmptyReturnsZeroValue(t *testing.T) {
	c := HistogramOf(nil, 10, 0)
	if c.Buckets != nil {
		t.Errorf("Buckets = %v, want nil", c.Buckets)
	}
}

func TestHistogramOf_FlatDistributionUsesSingleBucket(t *testing.T) {
	c := HistogramOf([]float64{100, 100, 100}, 10, 100)
	if len(c.Buckets) != 1 {
		t.Errorf("len(Buckets) = %d, want 1 (degenerate)", len(c.Buckets))
	}
	if c.Buckets[0] != 3 {
		t.Errorf("Buckets[0] = %d, want 3", c.Buckets[0])
	}
}

func TestHistogramOf_BucketCountsSumToInputLen(t *testing.T) {
	samples := []float64{100, 110, 120, 130, 140, 150, 160, 170, 180, 190}
	c := HistogramOf(samples, 5, 145)
	total := 0
	for _, b := range c.Buckets {
		total += b
	}
	if total != len(samples) {
		t.Errorf("bucket sum = %d, want %d", total, len(samples))
	}
	if c.Min != 100 || c.Max != 190 {
		t.Errorf("Min/Max = %v/%v, want 100/190", c.Min, c.Max)
	}
	if c.Threshold != 145 {
		t.Errorf("Threshold = %v, want 145", c.Threshold)
	}
}

func TestHistogramOf_BucketsBelowTwoClampedToTwo(t *testing.T) {
	c := HistogramOf([]float64{1, 2, 3, 4}, 1, 0)
	if len(c.Buckets) != 2 {
		t.Errorf("len(Buckets) = %d, want 2 (clamped)", len(c.Buckets))
	}
}
