package ground

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"golang.org/x/time/rate"
)

// withFlixBusAutocomplete points FlixBus city lookup at a local server that
// answers every autocomplete query with items; no items means FlixBus has
// never heard of the place.
func withFlixBusAutocomplete(t *testing.T, items []flixbusAutocompleteItem) {
	t.Helper()
	if items == nil {
		items = []flixbusAutocompleteItem{}
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if strings.Contains(r.URL.Path, "autocomplete") {
			_ = json.NewEncoder(w).Encode(items)
			return
		}
		http.NotFound(w, r)
	}))
	origClient, origLimiter := httpClient, flixbusLimiter
	httpClient = &http.Client{Transport: &urlRewriter{base: srv.URL}, Timeout: 5 * time.Second}
	flixbusLimiter = rate.NewLimiter(rate.Limit(1000), 1)
	t.Cleanup(func() {
		srv.Close()
		httpClient, flixbusLimiter = origClient, origLimiter
	})
}
