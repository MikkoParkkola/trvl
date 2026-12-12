package ground

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// MIK-11195: Distribusion names a station code on every connection, and its
// included station resources carry coordinates. The stops take both; a code
// with no matching station resource still yields the id but no coordinates.
func TestDistribusionStopsCarryStationCodeAndCoordinates(t *testing.T) {
	north, east := 60.1699, 24.9384
	payload, err := json.Marshal(distribusionJSONAPI{
		Data: []distribusionData{{
			ID: "c1", Type: "connection",
			Attributes: distribusionConnectionAttrs{
				DepartureTime: "2026-06-01T08:00:00", ArrivalTime: "2026-06-01T10:30:00",
				DurationInMinutes: 150, LowestPrice: 1800, Currency: "EUR", TrafficType: "bus",
				DepartureStationCode: "STN-A", ArrivalStationCode: "STN-B", Available: true,
			},
		}},
		Included: []distribusionIncluded{{
			ID: "STN-A", Type: "station",
			Attributes: distribusionIncludedAttrs{Name: "Alpha", City: "Helsinki", Lat: &north, Lon: &east},
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, string(payload)) })
	srv := httptest.NewServer(mux)
	defer srv.Close()

	t.Setenv("DISTRIBUSION_API_KEY", "k")
	oldClient, oldLimiter := distribusionHTTPClient, distribusionLimiter
	distribusionHTTPClient = &http.Client{Timeout: 5 * time.Second, Transport: &mockDistribusionTransport{real: srv.URL, original: distribusionAPIBase}}
	distribusionLimiter = newProviderLimiter(time.Millisecond)
	defer func() { distribusionHTTPClient, distribusionLimiter = oldClient, oldLimiter }()

	routes, err := SearchDistribusion(context.Background(), "Helsinki", "Tallinn", "2026-06-01", "EUR")
	if err != nil || len(routes) != 1 {
		t.Fatalf("routes = %d, err = %v", len(routes), err)
	}
	dep, arr := routes[0].Departure, routes[0].Arrival
	if dep.ID != "STN-A" || dep.Provider != "distribusion" || !pointIs(dep, north, east) {
		t.Errorf("departure = %+v, want station code, provider and the station's coordinates", dep)
	}
	if arr.ID != "STN-B" || arr.Provider != "distribusion" || !noPoint(arr) {
		t.Errorf("arrival = %+v, want the code but no coordinates: no station resource came with it", arr)
	}
}
