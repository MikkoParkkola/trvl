package points

import "testing"

// TestGreatCircleDistance_UsesConsolidatedCoords pins that mileage estimates
// know BER and SAI (the old points table had neither).
func TestGreatCircleDistance_UsesConsolidatedCoords(t *testing.T) {
	if d := greatCircleDistanceKm("BER", "SAI"); d < 8000 || d > 10000 {
		t.Errorf("greatCircleDistanceKm(BER, SAI) = %d km, want about 9000", d)
	}
}
