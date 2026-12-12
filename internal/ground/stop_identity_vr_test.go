package ground

import "testing"

// MIK-11195: VR (Digitransit) reports the name and coordinates of every stop
// of a leg, and its station table holds the coordinates of the searched
// stations. The stops carry those coordinates; there is no stop id to carry.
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
			From:      digitransitStop{Name: "Helsinki asema", Lat: 60.1719, Lon: 24.9414},
			To:        digitransitStop{Name: "Tampere asema", Lat: 61.4978, Lon: 23.7610},
		}},
	}}

	got := parseDigitransitItineraries(itineraries, origin, target, "2030-03-17", "EUR")
	if len(got) != 1 {
		t.Fatalf("got %d routes, want 1", len(got))
	}
	route := got[0]
	if route.Departure.Lat != 60.1719 || route.Departure.Lon != 24.9414 || route.Departure.ID != "" {
		t.Errorf("route departure = %+v, want the station's coordinates and no id", route.Departure)
	}
	if route.Arrival.Lat != 61.4978 || route.Arrival.Lon != 23.7610 {
		t.Errorf("route arrival = %+v, want the station's coordinates", route.Arrival)
	}
	if len(route.Legs) != 1 {
		t.Fatalf("got %d legs, want 1", len(route.Legs))
	}
	leg := route.Legs[0]
	if leg.Departure.Lat != 60.1719 || leg.Arrival.Lon != 23.7610 {
		t.Errorf("leg stops = %+v / %+v, want the coordinates of the leg's own stops", leg.Departure, leg.Arrival)
	}
}
