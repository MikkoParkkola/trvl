package trip

import (
	"context"
	"strings"
	"sync"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/batchexec"
	"github.com/MikkoParkkola/trvl/internal/flights"
	"github.com/MikkoParkkola/trvl/internal/models"
	"github.com/MikkoParkkola/trvl/internal/searchctx"
)

// pageLetOut tries a search context's Google page against a closed local
// port: true when the request was let out, false when the one-page
// allowance answered "not asked" (MIK-11488 RT.7).
func pageLetOut(ctx context.Context, from, to, day string) bool {
	_, err := flights.SearchGooglePage(ctx, batchexec.NewTestClient("http://127.0.0.1:1"), from, to, day, flights.SearchOptions{})
	return err != nil && !strings.HasPrefix(err.Error(), "not asked")
}

// A trip plan is one user action. A round trip's page goes to its native
// round-trip search; a one-way plan's to its outbound. The other legs are
// priced by the other providers.
func TestPlanGivesThePageToItsPrimaryFlightSearch(t *testing.T) {
	out, ret, rt := planFlightContexts(t.Context(), true)
	got := []bool{pageLetOut(out, "HEL", "BCN", "2026-07-01"), pageLetOut(ret, "BCN", "HEL", "2026-07-08"), pageLetOut(rt, "HEL", "BCN", "2026-07-01")}
	if got[0] || got[1] || !got[2] {
		t.Errorf("round trip: outbound, return, round trip asked Google %v; want [false false true]", got)
	}
	out, _, _ = planFlightContexts(t.Context(), false)
	if !pageLetOut(out, "HEL", "BCN", "2026-07-01") {
		t.Error("one-way plan: the outbound did not ask Google")
	}
}

// A trip cost is one user action: its outbound asks Google, its return not.
func TestTripCostGivesThePageToTheOutbound(t *testing.T) {
	out, ret := costFlightContexts(t.Context())
	if !pageLetOut(out, "HEL", "BCN", "2026-07-01") || pageLetOut(ret, "BCN", "HEL", "2026-07-08") {
		t.Error("want the outbound, and only the outbound, to ask Google")
	}
}

// Neither a plan nor a cost shows a savings result, so none of their flight
// searches starts a savings pass (MIK-11544).
func TestPlanAndCostSearchesRunNoSavingsPass(t *testing.T) {
	out, ret, rt := planFlightContexts(t.Context(), true)
	cOut, cRet := costFlightContexts(t.Context())
	for i, ctx := range []context.Context{out, ret, rt, cOut, cRet} {
		if !searchctx.SavingsPassSuppressed(ctx) {
			t.Errorf("context %d (plan out, ret, rt; cost out, ret) may start a savings pass", i)
		}
	}
}

// A multi-city optimisation is one user action: of all the legs it prices,
// only home to the first city the user named asks Google.
func TestMultiCityGivesThePageToTheFirstLeg(t *testing.T) {
	before := searchLeg
	t.Cleanup(func() { searchLeg = before })
	var mu sync.Mutex
	var asked []string
	cities := []string{"BCN", "ROM"}
	order := newPrimaryWaits("HEL", cities)
	searchLeg = func(ctx context.Context, _ *batchexec.Client, from, to, day string, _ flights.SearchOptions) (*models.FlightSearchResult, error) {
		order.around(ctx, from, to, func() {
			if pageLetOut(ctx, from, to, day) {
				mu.Lock()
				asked = append(asked, from+"-"+to)
				mu.Unlock()
			}
		})
		fare := models.FlightResult{Price: 100, Currency: "EUR"}
		return &models.FlightSearchResult{Success: true, Count: 1, Flights: []models.FlightResult{fare}}, nil
	}
	if _, err := OptimizeMultiCity(t.Context(), "HEL", cities, MultiCityOptions{DepartDate: "2026-07-01"}); err != nil {
		t.Fatal(err)
	}
	if order.timedOut {
		t.Fatal("the first leg waited 5 s for the other legs")
	}
	if len(asked) != 1 || asked[0] != "HEL-BCN" {
		t.Fatalf("legs that asked Google: %v; want only HEL-BCN", asked)
	}
}

func TestPlanTrip_RejectsNonPositiveGuests(t *testing.T) {
	for _, guests := range []int{0, -2} {
		t.Run("guests", func(t *testing.T) {
			_, err := PlanTrip(t.Context(), PlanInput{
				Origin:      "HEL",
				Destination: "BCN",
				DepartDate:  "2026-07-01",
				ReturnDate:  "2026-07-08",
				Guests:      guests,
			})
			if err == nil {
				t.Fatal("expected error for nonpositive guests")
			}
			if got := err.Error(); got != "guests must be at least 1" {
				t.Fatalf("error = %q, want %q", got, "guests must be at least 1")
			}
		})
	}
}
