package flights

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/MikkoParkkola/trvl/internal/models"
	"github.com/MikkoParkkola/trvl/internal/testutil"
)

// TestUnitedCanaryProbe is an early warning for airline agent-policy drift.
// It runs one EWR->SFO search for a departure 30 days out, a United hub route
// with many daily nonstops, and fails when no itinerary has a United leg.
// Errors classified as transient skip. trvl makes no automated use of
// united.com; it reads fares from Google Flights and the other default
// sources and hands booking to the traveller. Opt-in via TRVL_TEST_LIVE_PROBES=1.
func TestUnitedCanaryProbe(t *testing.T) {
	testutil.RequireLiveProbe(t)

	day := time.Now().AddDate(0, 0, 30).Format("2006-01-02")
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	res, err := SearchFlights(ctx, "EWR", "SFO", day, SearchOptions{})
	testutil.SkipIfTransient(t, err)
	switch {
	case err != nil:
		t.Fatalf("EWR->SFO search failed: %v", err)
	case !res.Success && testutil.IsTransientMsg(res.Error):
		t.Skipf("transient provider noise, not a regression: %s", res.Error)
	case !res.Success:
		t.Fatalf("EWR->SFO search unsuccessful: %s", res.Error)
	case len(res.Flights) == 0:
		// A partial or blocked search (a provider refused, rate-limited or returned
		// 403) says nothing about absence; only a complete empty search fails.
		testutil.SkipIfNotComplete(t, res.Completeness)
		t.Fatal("EWR->SFO returned no itineraries")
	}

	withUA := 0
	seen := map[string]int{}
	providers := map[string]int{}
	for _, f := range res.Flights {
		providers[f.Provider]++
		hasUA := false
		for _, leg := range f.Legs {
			seen[leg.AirlineCode+" "+leg.Airline]++
			hasUA = hasUA || isUnited(leg.AirlineCode, leg.Airline)
		}
		if hasUA {
			withUA++
		}
	}
	if withUA == 0 && res.Completeness.State != models.CompletenessComplete {
		// A provider failed, so absence is not evidence (the result's own
		// contract forbids claiming "no flights" when incomplete).
		t.Skipf("search incomplete (%s, missing %v); cannot judge United absence", res.Completeness.State, res.Completeness.Missing)
	}
	if withUA == 0 {
		t.Fatalf("none of %d EWR->SFO itineraries on %s has a United (UA) leg; legs seen: %v; providers: %v", len(res.Flights), day, seen, providers)
	}
	t.Logf("EWR->SFO %s: %d of %d itineraries include United", day, withUA, len(res.Flights))
}

// isUnited matches by IATA code or, because some fallback providers return
// only the carrier name, by name.
func isUnited(code, name string) bool {
	if code == "UA" {
		return true
	}
	n := strings.ToLower(strings.TrimSpace(name))
	return n == "united" || n == "united airlines"
}
