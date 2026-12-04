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
