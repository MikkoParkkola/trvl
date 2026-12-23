package hotels

import "testing"

// resolvedBounds only peeks at what an earlier lookup found: no extent for a place that has none, and
// none for a place nobody resolved.
func TestResolvedBoundsReadsTheSharedCache(t *testing.T) {
	seedGeoAt(t, "BoundsCity-xyz", 1, 2)
	if b := resolvedBounds("BoundsCity-xyz"); b != nil {
		t.Errorf("bounds = %+v, want nil", b)
	}
	if b := resolvedBounds("NeverResolved-xyz"); b != nil {
		t.Errorf("unknown place bounds = %+v, want nil", b)
	}
}
