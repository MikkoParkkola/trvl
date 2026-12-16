package ground

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"golang.org/x/time/rate"

	"github.com/MikkoParkkola/trvl/internal/models"
)

// flixbusSearchWithStations runs one FlixBus search against a local server
// whose stations endpoint answers with the given status and body, and returns
// the single route found.
func flixbusSearchWithStations(t *testing.T, stationsStatus int, stationsBody string) models.GroundRoute {
	t.Helper()
	const from, to = "city-dep-0001", "city-arr-0002"
	names := map[string]string{from: "Origin City", to: "Target City"}

	mux := http.NewServeMux()
	mux.HandleFunc("/search/autocomplete/stations", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(stationsStatus)
		_, _ = io.WriteString(w, stationsBody)
	})
	mux.HandleFunc("/search/autocomplete/cities", func(w http.ResponseWriter, r *http.Request) {
		id := r.URL.Query().Get("q")
		_, _ = fmt.Fprintf(w, `[{"is_flixbus_city":true,"id":%q,"name":%q,"location":{"lat":49.5,"lon":9.1}}]`, id, names[id])
	})
	mux.HandleFunc("/search/service/v4/search", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, flixbusSyntheticSearch(from, to))
	})
	srv := httptest.NewServer(mux)

	prevClient, prevLimiter := httpClient, flixbusLimiter
	t.Cleanup(func() { srv.Close(); httpClient, flixbusLimiter = prevClient, prevLimiter })
	httpClient = &http.Client{Timeout: 5 * time.Second, Transport: &urlRewriter{base: srv.URL}}
	flixbusLimiter = rate.NewLimiter(rate.Inf, 1)

	routes, err := SearchFlixBus(context.Background(), from, to, "2027-06-01", SearchOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if len(routes) != 1 || len(routes[0].Legs) != 1 {
		t.Fatalf("got %d routes, want 1 with one leg", len(routes))
	}
	return routes[0]
}
