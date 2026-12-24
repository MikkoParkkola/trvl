package ground

import (
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/breaker"
	"github.com/MikkoParkkola/trvl/internal/models"
)

// useNominatim points the shared place lookup at a test server for one test. The place cache is keyed by
// the full address, so each call gets a path of its own: a new server can get a closed one's port.
func useNominatim(t *testing.T, srvURL string) {
	t.Helper()
	t.Setenv("TRVL_NOMINATIM_URL", fmt.Sprintf("%s/%d/search", srvURL, nominatimServers.Add(1)))
	t.Setenv("TRVL_ALLOW_LOCAL_PROVIDERS", "1")
}

var nominatimServers atomic.Int64

// The provider's own request errors still count toward the breaker; only the lookup step is exempt.
func TestProviderOwnErrorsStillTripTheBreaker(t *testing.T) {
	orig := groundBreaker
	groundBreaker = breaker.New()
	t.Cleanup(func() { groundBreaker = orig })
	for i := 0; i < breaker.DefaultThreshold; i++ {
		var wg sync.WaitGroup
		results := make(chan providerResult, 1)
		launchProvider(&wg, results, "transitous", func() ([]models.GroundRoute, error) {
			return nil, errors.New("transitous returned status 500")
		})
		wg.Wait()
		<-results
	}
	if !groundBreaker.Tripped("transitous") {
		t.Fatal("the provider's own failures must still trip the breaker")
	}
}

// A failed place lookup is reported as an unanswered provider, so the search reads partial, with a hint
// that the provider is not at fault.
func TestPlaceLookupFailureRowReadsPartialWithAHint(t *testing.T) {
	results := make(chan providerResult, 1)
	results <- providerResult{name: "transitous", err: fmt.Errorf("%w: from city: %w", errPlaceLookup, errors.New("nominatim returned status 500"))}
	close(results)
	_, failures, statuses := collectGroundResults(results)
	if len(failures) != 1 || len(statuses) != 1 {
		t.Fatalf("failures=%v statuses=%+v", failures, statuses)
	}
	st := statuses[0]
	if st.Status != models.StatusError || st.FixHint == "" {
		t.Fatalf("row = %+v", st)
	}
	if c := models.ComputeCompleteness(statuses); c.State == models.CompletenessComplete {
		t.Fatalf("completeness = %+v, want not complete", c)
	}
}
