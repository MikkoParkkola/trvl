package ground

import (
	"net/http"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/models"
)

// SYNTHETIC FIXTURE: hand-written, not a recorded response. Its shape (a JSON
// list of {id, name, address, location{lat,lon}, city{name}, country{code}})
// comes from Traviorel trvl.py:66-92, which reads this endpoint. The live probe
// TestLiveProbe_FlixBusStationCoordinates checks the real answer; if it differs,
// fix this fixture from that output.
const flixbusStationsSynthetic = `[
  {"id":"station-dep-77","name":"Origin Busbahnhof","address":"Hauptstr. 1","location":{"lat":50.1071,"lon":8.6637},"city":{"name":"Origin City"},"country":{"code":"DE"}},
  {"id":88,"name":"Target ZOB","address":"Platz 2","location":{"lat":0,"lon":13.5},"city":{"name":"Target City"},"country":{"code":"DE"}},
  {"id":"station-nocoord-5","name":"No Location","city":{"name":"Origin City"},"country":{"code":"DE"}}
]`

// MIK-11195 AC2: stops of a FlixBus search carry coordinates from the stations
// autocomplete, matched by station id. A real 0 survives.
func TestFlixBusStopsCarryStationCoordinates(t *testing.T) {
	r := flixbusSearchWithStations(t, http.StatusOK, flixbusStationsSynthetic)
	want := map[string]struct{ lat, lon float64 }{
		"departure": {50.1071, 8.6637},
		"arrival":   {0, 13.5}, // numeric station id 88, latitude a real 0
	}
	stops := map[string][2]models.GroundStop{
		"departure": {r.Departure, r.Legs[0].Departure},
		"arrival":   {r.Arrival, r.Legs[0].Arrival},
	}
	for side, pair := range stops {
		for i, got := range pair {
			if got.Lat == nil || got.Lon == nil || *got.Lat != want[side].lat || *got.Lon != want[side].lon {
				t.Errorf("%s stop %d coordinates = %v/%v, want %v/%v", side, i, got.Lat, got.Lon, want[side].lat, want[side].lon)
			}
		}
	}
}

// The coordinate lookup is optional: when the stations endpoint fails the
// search still returns its routes, with ids and no coordinates.
func TestFlixBusSearchSurvivesStationLookupFailure(t *testing.T) {
	r := flixbusSearchWithStations(t, http.StatusInternalServerError, "boom")
	if r.Departure.ID != "station-dep-77" || r.Departure.Provider != "flixbus" {
		t.Errorf("departure = %+v, want the station id kept", r.Departure)
	}
	for name, s := range map[string]models.GroundStop{
		"route departure": r.Departure, "route arrival": r.Arrival,
		"leg departure": r.Legs[0].Departure, "leg arrival": r.Legs[0].Arrival,
	} {
		if !noPoint(s) {
			t.Errorf("%s has coordinates without a stations answer: %+v", name, s)
		}
	}
}
