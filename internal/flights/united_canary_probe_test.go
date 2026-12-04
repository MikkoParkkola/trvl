package flights

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/MikkoParkkola/trvl/internal/testutil"
)

// TestUnitedCanaryProbe is an early warning for airline agent policy drift.
// United limited AI-agent access to united.com in November 2026. trvl never
// calls united.com: it reads fares from Google Flights and hands booking to
// the airline. EWR->SFO is a United hub route with many daily nonstops, so a
// result set with no UA leg means United fares vanished from search.
// Opt-in via TRVL_TEST_LIVE_PROBES=1.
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
		t.Fatal("EWR->SFO returned no itineraries")
	}

	withUA := 0
	seen := map[string]int{}
	for _, f := range res.Flights {
		hasUA := false
		for _, leg := range f.Legs {
			seen[leg.AirlineCode+" "+leg.Airline]++
			hasUA = hasUA || isUnited(leg.AirlineCode, leg.Airline)
		}
		if hasUA {
			withUA++
		}
	}
	if withUA == 0 {
		t.Fatalf("none of %d EWR->SFO itineraries on %s has a United (UA) leg; legs seen: %v", len(res.Flights), day, seen)
	}
	t.Logf("EWR->SFO %s: %d of %d itineraries include United", day, withUA, len(res.Flights))
}

// isUnited matches by IATA code or, because some fallback providers return
// only the carrier name, by name.
func isUnited(code, name string) bool {
	return code == "UA" || strings.EqualFold(strings.TrimSpace(name), "United Airlines")
}
