package ground

import "testing"

// MIK-11195: VR (Digitransit) reports the name and coordinates of every stop
// of a leg, and its station table holds the coordinates of the searched
// stations. The two differ here, so each stop must carry the coordinates of
// its own source. There is no stop id to carry, so no provider either.
func TestDigitransitStopsCarryCoordinates(t *testing.T) {
	origin := digitransitStation{Lat: 60.1719, Lon: 24.9414, Name: "Helsinki"}
	target := digitransitStation{Lat: 61.4978, Lon: 23.7610, Name: "Tampere"}

	const start int64 = 1_900_000_000_000
	itineraries := []digitransitItinerary{{
		StartTime: start,
		EndTime:   start + 5_400_000,
		Duration:  5400,
		Legs: []digitransitLeg{{
			Mode:      "RAIL",
			StartTime: start,
			EndTime:   start + 5_400_000,
			From:      digitransitStop{Name: "Helsinki asema", Lat: floatPtr(60.1711), Lon: floatPtr(24.9411)},
			To:        digitransitStop{Name: "Tampere asema", Lat: floatPtr(61.4989), Lon: floatPtr(23.7722)},
		}, {
			Mode:      "RAIL",
			StartTime: start + 5_400_000,
			EndTime:   start + 6_000_000,
			From:      digitransitStop{Name: "Tampere asema"},
			To:        digitransitStop{Name: "Lielahti", Lat: floatPtr(61.5), Lon: nil},
		}},
	}}

	got := parseDigitransitItineraries(itineraries, origin, target, "2030-03-17", "EUR")
	if len(got) != 1 {
		t.Fatalf("got %d routes, want 1", len(got))
	}
	route := got[0]
	if !pointIs(route.Departure, 60.1719, 24.9414) || route.Departure.ID != "" || route.Departure.Provider != "" {
		t.Errorf("route departure = %+v, want the station table's coordinates, no id, no provider", route.Departure)
	}
	if !pointIs(route.Arrival, 61.4978, 23.7610) {
		t.Errorf("route arrival = %+v, want the station table's coordinates", route.Arrival)
	}
	if len(route.Legs) != 2 {
		t.Fatalf("got %d legs, want 2", len(route.Legs))
	}
	first, second := route.Legs[0], route.Legs[1]
	if !pointIs(first.Departure, 60.1711, 24.9411) || !pointIs(first.Arrival, 61.4989, 23.7722) {
		t.Errorf("first leg stops = %+v / %+v, want the coordinates of the leg's own stops", first.Departure, first.Arrival)
	}
	if first.Departure.Provider != "" || first.Arrival.ID != "" {
		t.Errorf("first leg stops invented an identity: %+v / %+v", first.Departure, first.Arrival)
	}
	if !noPoint(second.Departure) {
		t.Errorf("a stop without coordinates got %+v", second.Departure)
	}
	if !noPoint(second.Arrival) {
		t.Errorf("half a coordinate pair survived: %+v", second.Arrival)
	}
}
