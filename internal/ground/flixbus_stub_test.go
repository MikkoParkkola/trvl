package ground

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/time/rate"
)

// flixbusStub records what FlixBus was asked: the autocomplete query strings
// and the (from, to) city IDs of route searches.
type flixbusStub struct {
	mu       sync.Mutex
	queries  []string
	searches [][2]string
}

func (s *flixbusStub) snapshot() (queries []string, searches [][2]string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.queries...), append([][2]string(nil), s.searches...)
}

// withFlixBusAutocomplete points FlixBus at a local server that answers every
// autocomplete query with items (none means FlixBus has never heard of the
// place) and every route search with no trips, and records both.
func withFlixBusAutocomplete(t *testing.T, items []flixbusAutocompleteItem) *flixbusStub {
	t.Helper()
	if items == nil {
		items = []flixbusAutocompleteItem{}
	}
	stub := &flixbusStub{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.Contains(r.URL.Path, "autocomplete"):
			stub.mu.Lock()
			stub.queries = append(stub.queries, r.URL.Query().Get("q"))
			stub.mu.Unlock()
			_ = json.NewEncoder(w).Encode(items)
		case strings.Contains(r.URL.Path, "/search/service/"):
			stub.mu.Lock()
			stub.searches = append(stub.searches, [2]string{r.URL.Query().Get("from_city_id"), r.URL.Query().Get("to_city_id")})
			stub.mu.Unlock()
			_, _ = w.Write([]byte(`{"trips":[]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	origClient, origLimiter := httpClient, flixbusLimiter
	httpClient = &http.Client{Transport: &urlRewriter{base: srv.URL}, Timeout: 5 * time.Second}
	flixbusLimiter = rate.NewLimiter(rate.Limit(1000), 1)
	t.Cleanup(func() {
		srv.Close()
		httpClient, flixbusLimiter = origClient, origLimiter
	})
	return stub
}
