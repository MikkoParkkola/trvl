package ground

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"golang.org/x/time/rate"
)

// MIK-11195: a FlixBus search names the station and the city of every stop.
// The station id is the provider's own id and goes on the stop. Coordinates
// are NOT in the search answer (the autocomplete only knows city centres), so
// none are put on the stop: nothing is invented.
func TestFlixBusStopsCarryStationIdAndNoInventedCoordinates(t *testing.T) {
	const depCity, arrCity = "city-dep-0001", "city-arr-0002"
	searchAnswer := `{"trips":[{"departure_city_id":"` + depCity + `","arrival_city_id":"` + arrCity + `","results":{
	  "r1":{"uid":"u1","status":"available","transfer_type":"Direct","provider":"flixbus",
	    "departure":{"date":"2027-06-01T08:00:00+02:00","city_id":"` + depCity + `","station_id":"station-dep-77"},
	    "arrival":{"date":"2027-06-01T12:00:00+02:00","city_id":"` + arrCity + `","station_id":"station-arr-88"},
	    "duration":{"hours":4,"minutes":0},"price":{"total":19.9,"original":19.9},"available":{"seats":10},
	    "legs":[{"means_of_transport":"bus",
	      "departure":{"date":"2027-06-01T08:00:00+02:00","city_id":"` + depCity + `","station_id":"station-dep-77"},
	      "arrival":{"date":"2027-06-01T12:00:00+02:00","city_id":"` + arrCity + `","station_id":"station-arr-88"}}]}}}]}`

	cityAnswer := func(id, name string) string {
		return `[{"id":"` + id + `","name":"` + name + `","country":"de","score":1,"location":{"lat":50.1,"lon":8.6},"is_flixbus_city":true}]`
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.Contains(r.URL.Path, "autocomplete") && r.URL.Query().Get("q") == depCity:
			_, _ = io.WriteString(w, cityAnswer(depCity, "Origin City"))
		case strings.Contains(r.URL.Path, "autocomplete"):
			_, _ = io.WriteString(w, cityAnswer(arrCity, "Target City"))
		case strings.Contains(r.URL.Path, "/search/service/"):
			_, _ = io.WriteString(w, searchAnswer)
		default:
			http.NotFound(w, r)
		}
	})
	srv := httptest.NewServer(mux)
	oldClient, oldLimiter := httpClient, flixbusLimiter
	httpClient = &http.Client{Transport: &urlRewriter{base: srv.URL}, Timeout: 5 * time.Second}
	flixbusLimiter = rate.NewLimiter(rate.Inf, 1)
	t.Cleanup(func() {
		srv.Close()
		httpClient, flixbusLimiter = oldClient, oldLimiter
	})

	found, err := SearchFlixBus(context.Background(), depCity, arrCity, "2027-06-01", SearchOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if len(found) != 1 || len(found[0].Legs) != 1 {
		t.Fatalf("got %d routes, want one with one leg", len(found))
	}
	route, leg := found[0], found[0].Legs[0]

	for name, stop := range map[string]struct {
		id       string
		gotID    string
		provider string
		lat, lon float64
	}{
		"route departure": {"station-dep-77", route.Departure.ID, route.Departure.Provider, route.Departure.Lat, route.Departure.Lon},
		"route arrival":   {"station-arr-88", route.Arrival.ID, route.Arrival.Provider, route.Arrival.Lat, route.Arrival.Lon},
		"leg departure":   {"station-dep-77", leg.Departure.ID, leg.Departure.Provider, leg.Departure.Lat, leg.Departure.Lon},
		"leg arrival":     {"station-arr-88", leg.Arrival.ID, leg.Arrival.Provider, leg.Arrival.Lat, leg.Arrival.Lon},
	} {
		if stop.gotID != stop.id || stop.provider != "flixbus" {
			t.Errorf("%s: id %q provider %q, want %q from flixbus", name, stop.gotID, stop.provider, stop.id)
		}
		if stop.lat != 0 || stop.lon != 0 {
			t.Errorf("%s carries coordinates (%v, %v) the search answer never gave", name, stop.lat, stop.lon)
		}
	}
}
