package hacks

import "testing"

// TestAirportDistance_UsesConsolidatedCoords pins that distance checks know
// BER and SAI (the old hacks table lacked SAI and held the closed TXL).
func TestAirportDistance_UsesConsolidatedCoords(t *testing.T) {
	if d := airportDistanceKm("BER", "SAI"); d < 8000 || d > 10000 {
		t.Errorf("airportDistanceKm(BER, SAI) = %.0f km, want about 9000", d)
	}
}
