package flights

import (
	"context"
	"fmt"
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
	if err != nil {
		t.Fatalf("EWR->SFO search failed: %v", err)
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
	switch v := unitedCanaryVerdict(res, withUA); v.kind {
	case canarySkip:
		t.Skip(v.msg)
	case canaryFail:
		t.Fatalf("%s (%d itineraries on %s; legs seen: %v; providers: %v)", v.msg, len(res.Flights), day, seen, providers)
	}
	t.Logf("EWR->SFO %s: %d of %d itineraries include United", day, withUA, len(res.Flights))
}

type canaryKind int

const (
	canaryPass canaryKind = iota
	canarySkip
	canaryFail
)

type canaryVerdict struct {
	kind canaryKind
	msg  string
}

// unitedCanaryVerdict is the canary's whole decision about a finished search, kept
// apart from the live call so the default suite can run it on fixtures: whether a
// result is a failure, a skip (a provider did not answer, so absence proves
// nothing) or a pass. withUA is the number of itineraries with a United leg.
func unitedCanaryVerdict(res *models.FlightSearchResult, withUA int) canaryVerdict {
	switch {
	case !res.Success && testutil.IsTransientMsg(res.Error):
		return canaryVerdict{canarySkip, "transient provider noise, not a regression: " + res.Error}
	case !res.Success:
		return canaryVerdict{canaryFail, "EWR->SFO search unsuccessful: " + res.Error}
	case len(res.Flights) > 0 && withUA > 0:
		return canaryVerdict{kind: canaryPass}
	}
	// Nothing found, or nothing from United. Read the search's own completeness
	// before calling that a failure: a provider that did not answer (refused,
	// rate-limited, HTTP 403) is no evidence of absence.
	if text := testutil.IncompleteSkipText(res.Completeness); text != "" {
		return canaryVerdict{canarySkip, text}
	}
	// The canary has always read a missing state as incomplete; keep that explicit,
	// since only a state that says complete proves an absence.
	if res.Completeness.State != models.CompletenessComplete {
		return canaryVerdict{canarySkip, fmt.Sprintf("search incomplete (state %q); cannot judge absence", res.Completeness.State)}
	}
	if len(res.Flights) == 0 {
		return canaryVerdict{canaryFail, "EWR->SFO returned no itineraries"}
	}
	return canaryVerdict{canaryFail, "no EWR->SFO itinerary has a United (UA) leg"}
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
