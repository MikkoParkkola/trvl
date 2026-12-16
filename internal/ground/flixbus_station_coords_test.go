package ground

import (
	"net/http"
	"reflect"
	"testing"
	"time"

	"github.com/MikkoParkkola/trvl/internal/models"
)

// SYNTHETIC FIXTURES: hand-written, not recorded responses. Their shape (a JSON
// list of {id, name, address, location{lat,lon}, city{name}, country{code}})
// comes from Traviorel trvl.py:66-92, which reads this endpoint. The live probe
// TestLiveProbe_FlixBusStationCoordinates checks the real answer; if it differs,
// fix these fixtures from that output. Each city name gets its own list.
var flixbusStationLists = map[string]string{
	"Origin City": `[
	  {"id":"station-dep-77","name":"Origin Busbahnhof","address":"Hauptstr. 1","location":{"lat":50.1071,"lon":8.6637},"city":{"name":"Origin City"},"country":{"code":"DE"}},
	  {"id":"station-nocoord-5","name":"No Location","city":{"name":"Origin City"},"country":{"code":"DE"}}
	]`,
	"Target City": `[
	  {"id":88,"name":"Target ZOB","address":"Platz 2","location":{"lat":0,"lon":13.5},"city":{"name":"Target City"},"country":{"code":"DE"}},
	  {"id":"station-half-9","name":"Half Location","location":{"lat":47.5},"city":{"name":"Target City"},"country":{"code":"DE"}}
	]`,
}

func pointOf(s models.GroundStop) (float64, float64, bool) {
	if s.Lat == nil || s.Lon == nil {
		return 0, 0, false
	}
	return *s.Lat, *s.Lon, true
}

// MIK-11195 AC2: stops of a FlixBus search carry coordinates from the stations
// autocomplete, matched by station id. A real 0 survives; a station listed with
// half a location stays bare; each city is asked about exactly once.
func TestFlixBusStopsCarryStationCoordinates(t *testing.T) {
	out := runFlixbusSearch(t, flixbusRun{stationLists: flixbusStationLists})
	if len(out.routes) != 2 {
		t.Fatalf("got %d routes, want 2", len(out.routes))
	}
	cheap, dear := out.routes[0], out.routes[1] // sorted by price

	for i, stop := range []models.GroundStop{cheap.Departure, cheap.Legs[0].Departure, dear.Departure} {
		if lat, lon, ok := pointOf(stop); !ok || lat != 50.1071 || lon != 8.6637 {
			t.Errorf("departure stop %d = %v/%v/%v, want 50.1071/8.6637", i, lat, lon, ok)
		}
	}
	for i, stop := range []models.GroundStop{cheap.Arrival, cheap.Legs[0].Arrival} {
		if lat, lon, ok := pointOf(stop); !ok || lat != 0 || lon != 13.5 {
			t.Errorf("arrival stop %d = %v/%v/%v, want a real 0 and 13.5 (numeric station id 88)", i, lat, lon, ok)
		}
	}
	if !noPoint(dear.Arrival) || !noPoint(dear.Legs[0].Arrival) {
		t.Errorf("a station listed with latitude only got a point: %+v", dear.Arrival)
	}
	if want := []string{"Origin City", "Target City"}; !reflect.DeepEqual(out.stationQueries, want) {
		t.Errorf("stations queries = %v, want %v", out.stationQueries, want)
	}
}

// The coordinate lookup is optional: when the stations endpoint fails the
// search still returns its routes, with ids and no coordinates.
func TestFlixBusSearchSurvivesStationLookupFailure(t *testing.T) {
	out := runFlixbusSearch(t, flixbusRun{stationStatus: http.StatusInternalServerError, stationLists: map[string]string{"Origin City": "boom", "Target City": "boom"}})
	if len(out.routes) != 2 || out.routes[0].Departure.ID != "station-dep-77" || out.routes[0].Departure.Provider != "flixbus" {
		t.Fatalf("routes = %+v, want both routes with the station id kept", out.routes)
	}
	for _, r := range out.routes {
		for _, s := range []models.GroundStop{r.Departure, r.Arrival, r.Legs[0].Departure, r.Legs[0].Arrival} {
			if !noPoint(s) {
				t.Errorf("coordinates without a stations answer: %+v", s)
			}
		}
	}
}

// The lookups run on a budget of their own: a stalled stations endpoint must
// not hold the search past it, and the routes come back with what was collected.
func TestFlixBusStationLookupHasItsOwnBudget(t *testing.T) {
	prev := flixbusEnrichBudget
	flixbusEnrichBudget = 150 * time.Millisecond
	t.Cleanup(func() { flixbusEnrichBudget = prev })

	out := runFlixbusSearch(t, flixbusRun{stationDelay: 4 * time.Second, stationLists: flixbusStationLists})
	if len(out.routes) != 2 {
		t.Fatalf("got %d routes, want 2", len(out.routes))
	}
	if out.searchDuration > 2*time.Second {
		t.Errorf("search took %v with a 150ms lookup budget", out.searchDuration)
	}
	if !noPoint(out.routes[0].Departure) {
		t.Errorf("coordinates from a stalled endpoint: %+v", out.routes[0].Departure)
	}
}

// A search with no available result has no stops to place, so no city is asked.
func TestFlixBusNoStationLookupWithoutAvailableRoutes(t *testing.T) {
	out := runFlixbusSearch(t, flixbusRun{resultStatus: "sold_out", stationLists: flixbusStationLists})
	if len(out.routes) != 0 {
		t.Fatalf("got %d routes, want 0", len(out.routes))
	}
	if len(out.stationQueries) != 0 {
		t.Errorf("stations queried %v for a search with no routes", out.stationQueries)
	}
}
