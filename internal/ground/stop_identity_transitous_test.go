package ground

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"golang.org/x/time/rate"
)

// answerTransitousWith makes SearchTransitous read body instead of the network.
func answerTransitousWith(t *testing.T, body string) {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, body)
	})
	srv := httptest.NewServer(mux)
	oldClient, oldLimiter := transitousClient, transitousLimiter
	transitousLimiter = rate.NewLimiter(rate.Inf, 1)
	transitousClient = &http.Client{Transport: &redirectTransport{target: srv.URL}, Timeout: 5 * time.Second}
	t.Cleanup(func() {
		srv.Close()
		transitousClient, transitousLimiter = oldClient, oldLimiter
	})
}

// MIK-11195: Transitous names a stop id and coordinates for the stops it
// knows. The route and its legs carry what was named and nothing more.
func TestTransitousStopsCarryIdAndCoordinates(t *testing.T) {
	answerTransitousWith(t, `{"itineraries":[{
	  "startTime":"2027-05-04T06:10:00Z","endTime":"2027-05-04T12:30:00Z","duration":22800,"transfers":0,
	  "legs":[
	    {"mode":"WALK","startTime":"2027-05-04T06:10:00Z","endTime":"2027-05-04T06:25:00Z","duration":900,
	     "from":{"name":"ORIGIN"},"to":{"name":"Amsterdam Centraal"}},
	    {"mode":"RAIL","startTime":"2027-05-04T06:30:00Z","endTime":"2027-05-04T12:20:00Z","duration":21000,
	     "from":{"name":"Amsterdam Centraal","stopId":"nl_asd_7","lat":52.3789,"lon":4.9003},
	     "to":{"name":"Berlin Hauptbahnhof","lat":52.5251,"lon":13.3694}}
	  ]}]}`)

	found, searchErr := SearchTransitous(context.Background(), 52.37, 4.89, 52.52, 13.40, "2027-05-04")
	if searchErr != nil {
		t.Fatal(searchErr)
	}
	if len(found) != 1 || len(found[0].Legs) != 1 {
		t.Fatalf("got %d routes, want one with one rail leg", len(found))
	}
	route, leg := found[0], found[0].Legs[0]

	if d := route.Departure; d.ID != "nl_asd_7" || d.Provider != "transitous" || !pointIs(d, 52.3789, 4.9003) {
		t.Errorf("route departure = %+v, want the first station's id, provider and coordinates", d)
	}
	if a := route.Arrival; a.ID != "" || a.Provider != "" || !pointIs(a, 52.5251, 13.3694) {
		t.Errorf("route arrival = %+v, want coordinates only: the source named no id, so no provider either", a)
	}
	if leg.Departure.ID != "nl_asd_7" || !pointIs(leg.Departure, 52.3789, 4.9003) {
		t.Errorf("leg departure = %+v", leg.Departure)
	}
	if leg.Arrival.ID != "" || leg.Arrival.Provider != "" || !pointIs(leg.Arrival, 52.5251, 13.3694) {
		t.Errorf("leg arrival = %+v", leg.Arrival)
	}
}

// A place that names nothing but itself yields a stop with no identity, and a
// coordinate of 0 is kept: it is a place on the map, not a missing value.
func TestTransitousStopWithoutIdentityOrWithZeroCoordinate(t *testing.T) {
	answerTransitousWith(t, `{"itineraries":[{
	  "startTime":"2027-05-04T06:10:00Z","endTime":"2027-05-04T08:00:00Z","duration":6600,"transfers":0,
	  "legs":[
	    {"mode":"BUS","startTime":"2027-05-04T06:10:00Z","endTime":"2027-05-04T08:00:00Z","duration":6600,
	     "from":{"name":"Pier","stopId":""},
	     "to":{"name":"Meridian stop","lat":51.4769,"lon":0}}
	  ]}]}`)

	found, searchErr := SearchTransitous(context.Background(), 51.0, 1.0, 51.5, 0.0, "2027-05-04")
	if searchErr != nil {
		t.Fatal(searchErr)
	}
	if len(found) != 1 || len(found[0].Legs) != 1 {
		t.Fatalf("got %d routes, want one with one leg", len(found))
	}
	leg := found[0].Legs[0]
	if d := leg.Departure; d.ID != "" || d.Provider != "" || !noPoint(d) {
		t.Errorf("leg departure = %+v, want a bare stop", d)
	}
	if !pointIs(leg.Arrival, 51.4769, 0) {
		t.Errorf("leg arrival = %+v, want the zero longitude kept", leg.Arrival)
	}
}
