package ground

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"golang.org/x/time/rate"
)

// A city-centre point needs local transit to reach the main station. Local
// feeds often end weeks before national rail timetables do, so with MOTIS's
// default 15-minute walk limit a search a month out returned no itinerary
// (Paris centre to Lyon centre for 2027-01-03, checked live 2026-12-04).
// The request must allow an hour's walk at each end.
func TestTransitousAllowsLongFirstAndLastMile(t *testing.T) {
	seen := make(chan url.Values, 1)
	stub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen <- r.URL.Query()
		_, _ = w.Write([]byte(`{"itineraries":[]}`))
	}))
	defer stub.Close()

	savedClient, savedLimiter := transitousClient, transitousLimiter
	defer func() { transitousClient, transitousLimiter = savedClient, savedLimiter }()
	transitousLimiter = rate.NewLimiter(rate.Inf, 1)
	transitousClient = &http.Client{Timeout: 5 * time.Second, Transport: &redirectTransport{target: stub.URL}}

	if _, err := SearchTransitous(context.Background(), 48.8566, 2.3522, 45.764, 4.8357, "2027-01-03"); err != nil {
		t.Fatal(err)
	}
	q := <-seen
	for _, k := range []string{"maxPreTransitTime", "maxPostTransitTime"} {
		if q.Get(k) != "3600" {
			t.Errorf("%s = %q, want 3600", k, q.Get(k))
		}
	}
}

// With an hour's walk allowed, the itinerary starts and ends on foot. The
// summary names the first and last station, so its times and duration must be
// the train's, not the walk's (Gare de Lyon 08:58, not 07:58).
func TestTransitousSummaryUsesStationTimes(t *testing.T) {
	body := `{"itineraries":[{"duration":10800,"startTime":"2027-01-03T07:58:00Z","endTime":"2027-01-03T10:58:00Z","transfers":0,"legs":[
	 {"mode":"WALK","duration":3600,"startTime":"2027-01-03T07:58:00Z","endTime":"2027-01-03T08:58:00Z","from":{"name":"START"},"to":{"name":"Paris Gare de Lyon"}},
	 {"mode":"HIGHSPEED_RAIL","duration":7140,"startTime":"2027-01-03T08:58:00Z","endTime":"2027-01-03T10:57:00Z","from":{"name":"Paris Gare de Lyon"},"to":{"name":"Lyon Part Dieu"}},
	 {"mode":"WALK","duration":60,"startTime":"2027-01-03T10:57:00Z","endTime":"2027-01-03T10:58:00Z","from":{"name":"Lyon Part Dieu"},"to":{"name":"END"}}]}]}`
	stub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(body))
	}))
	defer stub.Close()
	savedClient, savedLimiter := transitousClient, transitousLimiter
	defer func() { transitousClient, transitousLimiter = savedClient, savedLimiter }()
	transitousLimiter = rate.NewLimiter(rate.Inf, 1)
	transitousClient = &http.Client{Timeout: 5 * time.Second, Transport: &redirectTransport{target: stub.URL}}

	routes, err := SearchTransitous(context.Background(), 48.8566, 2.3522, 45.764, 4.8357, "2027-01-03")
	if err != nil || len(routes) != 1 {
		t.Fatalf("routes=%d err=%v", len(routes), err)
	}
	r := routes[0]
	if r.Departure.Station != "Paris Gare de Lyon" || r.Departure.Time != "2027-01-03T08:58:00Z" {
		t.Errorf("departure = %s %s, want Paris Gare de Lyon at the train's 08:58", r.Departure.Station, r.Departure.Time)
	}
	if r.Arrival.Time != "2027-01-03T10:57:00Z" || r.Duration != 119 {
		t.Errorf("arrival %s duration %d, want 10:57 and 119 minutes", r.Arrival.Time, r.Duration)
	}
}
