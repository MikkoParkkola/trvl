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

	"github.com/MikkoParkkola/trvl/internal/models"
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
	      "arrival":{"date":"2027-06-01T12:00:00+02:00","city_id":"` + arrCity + `","station_id":"station-arr-88"}}]},
	  "r2":{"uid":"u2","status":"available","transfer_type":"Direct","provider":"flixbus",
	    "departure":{"date":"2027-06-01T09:00:00+02:00","city_id":"` + depCity + `","station_id":""},
	    "arrival":{"date":"2027-06-01T13:00:00+02:00","city_id":"` + arrCity + `","station_id":""},
	    "duration":{"hours":4,"minutes":0},"price":{"total":25,"original":25},"available":{"seats":3},
	    "legs":[{"means_of_transport":"bus",
	      "departure":{"date":"2027-06-01T09:00:00+02:00","city_id":"` + depCity + `","station_id":""},
	      "arrival":{"date":"2027-06-01T13:00:00+02:00","city_id":"` + arrCity + `","station_id":""}}]}}}]}`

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
	if len(found) != 2 {
		t.Fatalf("got %d routes, want 2", len(found))
	}
	var route, bare models.GroundRoute
	for _, r := range found {
		if r.Price == 19.9 {
			route = r
		} else {
			bare = r
		}
	}
	if len(route.Legs) != 1 || len(bare.Legs) != 1 {
		t.Fatalf("legs = %d / %d, want one each", len(route.Legs), len(bare.Legs))
	}
	leg := route.Legs[0]

	for name, stop := range map[string]struct {
		id  string
		got models.GroundStop
	}{
		"route departure": {"station-dep-77", route.Departure},
		"route arrival":   {"station-arr-88", route.Arrival},
		"leg departure":   {"station-dep-77", leg.Departure},
		"leg arrival":     {"station-arr-88", leg.Arrival},
	} {
		if stop.got.ID != stop.id || stop.got.Provider != "flixbus" {
			t.Errorf("%s: id %q provider %q, want %q from flixbus", name, stop.got.ID, stop.got.Provider, stop.id)
		}
		if !noPoint(stop.got) {
			t.Errorf("%s carries coordinates the search answer never gave: %+v", name, stop.got)
		}
	}

	// A stop with an empty station id is bare: no id, and no provider either.
	for name, s := range map[string]models.GroundStop{
		"route departure": bare.Departure, "route arrival": bare.Arrival,
		"leg departure": bare.Legs[0].Departure, "leg arrival": bare.Legs[0].Arrival,
	} {
		if s.ID != "" || s.Provider != "" {
			t.Errorf("%s with no station id = %+v, want no id and no provider", name, s)
		}
	}
}
