package flights

import (
	"context"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/batchexec"
	"github.com/MikkoParkkola/trvl/internal/models"
	"github.com/MikkoParkkola/trvl/internal/searchctx"
)

// MIK-11544: the sweep's partial text names only what happened.

const sweep429 = "skiplagged init: skiplagged: init HTTP 429"

// sweepDayWith is one day where Skiplagged refused, easyJet is not configured
// (its own status, whose explanation reads as a block), and kiwi is Kiwi's.
func sweepDayWith(t *testing.T, kiwi models.ProviderStatus) *models.FlightSearchResult {
	t.Helper()
	t.Setenv("EASYJET_API_BASE", "")
	easyjet := runEasyjetProvider(context.Background(), nil, "LIS", "AMS", "2027-03-01", "EUR", SearchOptions{}).status
	if easyjet.Status != models.StatusNotConfigured || easyjet.EffectiveReason() != models.ReasonBlocked {
		t.Fatalf("fixture: easyJet status %q reason %q, want not_configured read as blocked", easyjet.Status, easyjet.EffectiveReason())
	}
	return &models.FlightSearchResult{Success: true, ProviderStatuses: []models.ProviderStatus{
		{ID: "google_flights", Name: "Google Flights", Status: models.StatusSkipped, Error: "not asked"},
		kiwi,
		{ID: "skiplagged", Name: "Skiplagged", Status: models.StatusRateLimited, Error: sweep429},
		easyjet,
	}}
}

var kiwiEmpty = models.ProviderStatus{ID: "kiwi", Name: "Kiwi", Status: models.StatusCheckedNoHit}

func sweepPartialFor(t *testing.T, kiwi models.ProviderStatus) string {
	t.Helper()
	day := sweepDayWith(t, kiwi)
	stubDays(t, map[string]*models.FlightSearchResult{"2027-03-01": day, "2027-03-02": day, "2027-03-03": day})
	res, err := SearchDates(context.Background(), "LIS", "AMS", DateSearchOptions{FromDate: "2027-03-01", ToDate: "2027-03-03"})
	if err != nil {
		t.Fatalf("err = %v", err)
	}
	return res.Partial
}

// C: a source the user never switched on did not refuse anything.
func TestSweepPartial_NotConfiguredIsNoRefusal(t *testing.T) {
	got := sweepPartialFor(t, kiwiEmpty)
	if strings.Contains(got, "easyJet") {
		t.Fatalf("partial names the unconfigured easyJet: %q", got)
	}
	want := "Skiplagged refused (rate_limited: " + sweep429 + ") and was not asked again in this range."
	if !strings.Contains(got, want) {
		t.Fatalf("partial = %q, want it to contain %q", got, want)
	}
	if strings.Contains(got, "later days") || strings.Contains(got, "refused on") {
		t.Fatalf("partial names a day for the refusal: %q", got)
	}
}

// A: a source that answered empty on every day is named, without a cause.
func TestSweepPartial_NamesSourceEmptyEveryDay(t *testing.T) {
	got := sweepPartialFor(t, kiwiEmpty)
	if want := "Kiwi returned no flights on any of the 3 days."; !strings.Contains(got, want) {
		t.Fatalf("partial = %q, want it to contain %q", got, want)
	}
	// A source with fares on a day is not named.
	if got := sweepPartialFor(t, models.ProviderStatus{ID: "kiwi", Name: "Kiwi", Status: models.StatusOK, Results: 2}); strings.Contains(got, "Kiwi") {
		t.Fatalf("partial names Kiwi, which had fares: %q", got)
	}
}

// D: a sweep keeps only each day's cheapest fare, so no day starts a savings
// pass whose result nothing shows.
func TestSearchDates_DaysRunNoSavingsPass(t *testing.T) {
	var days, suppressed atomic.Int32
	prev := searchDateFlights
	t.Cleanup(func() { searchDateFlights = prev })
	searchDateFlights = func(ctx context.Context, _ *batchexec.Client, _, _, _ string, _ SearchOptions) (*models.FlightSearchResult, error) {
		days.Add(1)
		if searchctx.SavingsPassSuppressed(ctx) {
			suppressed.Add(1)
		}
		return &models.FlightSearchResult{Success: true}, nil
	}
	if _, err := SearchDates(context.Background(), "LIS", "AMS", DateSearchOptions{FromDate: "2027-03-01", ToDate: "2027-03-03"}); err != nil {
		t.Fatalf("err = %v", err)
	}
	if days.Load() != 3 || suppressed.Load() != 3 {
		t.Fatalf("%d of %d days ran with the savings pass off, want all 3", suppressed.Load(), days.Load())
	}
}
