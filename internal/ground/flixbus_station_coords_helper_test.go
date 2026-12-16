package ground

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"golang.org/x/time/rate"

	"github.com/MikkoParkkola/trvl/internal/models"
)

// flixbusRun configures one FlixBus search against a local server.
type flixbusRun struct {
	resultStatus  string            // status of the search results; "" means available
	stationLists  map[string]string // stations answer body by city-name query
	stationStatus int               // HTTP status of the stations endpoint; 0 means 200
	stationDelay  time.Duration     // how long the stations endpoint stalls
}

// flixbusRunOutcome is what a flixbusRun saw.
type flixbusRunOutcome struct {
	routes         []models.GroundRoute
	stationQueries []string // the q of every stations request, in order
	searchDuration time.Duration
}

func runFlixbusSearch(t *testing.T, cfg flixbusRun) flixbusRunOutcome {
	t.Helper()
	const from, to = "city-dep-0001", "city-arr-0002"
	if cfg.resultStatus == "" {
		cfg.resultStatus = "available"
	}
	names := map[string]string{from: "Origin City", to: "Target City"}

	var mu sync.Mutex
	var asked []string
	mux := http.NewServeMux()
	mux.HandleFunc("/search/autocomplete/stations", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query().Get("q")
		mu.Lock()
		asked = append(asked, q)
		mu.Unlock()
		if cfg.stationDelay > 0 {
			select {
			case <-time.After(cfg.stationDelay):
			case <-r.Context().Done():
				return
			}
		}
		if cfg.stationStatus != 0 {
			w.WriteHeader(cfg.stationStatus)
		}
		_, _ = io.WriteString(w, cfg.stationLists[q])
	})
	mux.HandleFunc("/search/autocomplete/cities", func(w http.ResponseWriter, r *http.Request) {
		id := r.URL.Query().Get("q")
		_, _ = fmt.Fprintf(w, `[{"is_flixbus_city":true,"id":%q,"name":%q,"location":{"lat":49.5,"lon":9.1}}]`, id, names[id])
	})
	mux.HandleFunc("/search/service/v4/search", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, flixbusSyntheticSearch(from, to, cfg.resultStatus))
	})
	srv := httptest.NewServer(mux)

	prevClient, prevLimiter := httpClient, flixbusLimiter
	t.Cleanup(func() { srv.Close(); httpClient, flixbusLimiter = prevClient, prevLimiter })
	httpClient = &http.Client{Timeout: 5 * time.Second, Transport: &urlRewriter{base: srv.URL}}
	flixbusLimiter = rate.NewLimiter(rate.Inf, 1)

	began := time.Now()
	routes, err := SearchFlixBus(context.Background(), from, to, "2027-06-01", SearchOptions{})
	out := flixbusRunOutcome{routes: routes, searchDuration: time.Since(began)}
	if err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	out.stationQueries = append(out.stationQueries, asked...)
	mu.Unlock()
	return out
}
