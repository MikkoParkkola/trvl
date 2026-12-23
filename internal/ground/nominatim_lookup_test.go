package ground

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"golang.org/x/time/rate"

	"github.com/MikkoParkkola/trvl/internal/breaker"
	"github.com/MikkoParkkola/trvl/internal/models"
)

// A route over 6 cities searches 9 city pairs at once; every pair looks up both of its cities for
// Transitous. Each city must cost one public lookup, however many pairs ask for it at the same time.
// Counted per city against a local server in this test, not measured against the public one.
func TestRouteLegsLookUpEachCityOnce(t *testing.T) {
	var mu sync.Mutex
	perCity := map[string]int{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		perCity[r.URL.Query().Get("q")]++
		mu.Unlock()
		time.Sleep(200 * time.Millisecond) // hold the answer so every concurrent caller reaches the lookup
		_ = json.NewEncoder(w).Encode([]map[string]string{{"lat": "60.1", "lon": "24.9"}})
	}))
	defer srv.Close()
	useNominatim(t, srv.URL)

	trans := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(transitousResponse{Itineraries: []transitousItinerary{}})
	}))
	defer trans.Close()
	origClient, origLimiter := transitousClient, transitousLimiter
	transitousClient = &http.Client{Transport: &redirectTransport{target: trans.URL}, Timeout: 5 * time.Second}
	transitousLimiter = rate.NewLimiter(rate.Limit(1000), 20)
	t.Cleanup(func() { transitousClient, transitousLimiter = origClient, origLimiter })

	origin, dest := "routeonce-origin-xyz", "routeonce-dest-xyz"
	pairs := [][2]string{{origin, dest}}
	for i := 1; i <= 4; i++ {
		hub := fmt.Sprintf("routeonce-hub%d-xyz", i)
		pairs = append(pairs, [2]string{origin, hub}, [2]string{hub, dest})
	}

	var wg sync.WaitGroup
	for _, p := range pairs {
		wg.Add(1)
		go func(from, to string) {
			defer wg.Done()
			_, _ = searchTransitousByName(context.Background(), from, to, "2026-07-01")
		}(p[0], p[1])
	}
	wg.Wait()

	mu.Lock()
	defer mu.Unlock()
	if len(perCity) != 6 {
		t.Fatalf("looked up %d distinct cities, want 6: %v", len(perCity), perCity)
	}
	for city, n := range perCity {
		if n != 1 {
			t.Errorf("%s was looked up %d times, want 1", city, n)
		}
	}
}

// Our own place lookup failing is not a Transitous failure: it must not push the breaker toward its
// cooldown, however many searches hit it.
func TestPlaceLookupFailureDoesNotTripTheTransitousBreaker(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "down", http.StatusInternalServerError)
	}))
	defer srv.Close()
	useNominatim(t, srv.URL)

	orig := groundBreaker
	groundBreaker = breaker.New()
	t.Cleanup(func() { groundBreaker = orig })

	for i := 0; i <= breaker.DefaultThreshold; i++ {
		var wg sync.WaitGroup
		results := make(chan providerResult, 1)
		launchProvider(&wg, results, "transitous", func() ([]models.GroundRoute, error) {
			return searchTransitousByName(context.Background(), fmt.Sprintf("breaker-from-%d-xyz", i), fmt.Sprintf("breaker-to-%d-xyz", i), "2026-07-01")
		})
		wg.Wait()
		<-results
	}
	if groundBreaker.Tripped("transitous") {
		t.Fatal("place lookup failures tripped the Transitous breaker")
	}
}
