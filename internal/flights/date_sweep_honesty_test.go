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
	noKiwiWeeks(t)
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

// D: a search that asks for savings and one that does not never share an
// in-flight call or a memo entry, all else equal.
func TestSavingsWishSplitsTheSearchKey(t *testing.T) {
	plain := WithGoogleGrant(context.Background())
	if flightQueryKey(plain, nil, "LIS", "AMS", "2027-03-01", SearchOptions{}) == flightQueryKey(searchctx.WantSavings(plain), nil, "LIS", "AMS", "2027-03-01", SearchOptions{}) {
		t.Fatal("a search that shows a saving shares its key with one that does not")
	}
}

// C: a round trip's leg statuses carry "outbound:"/"inbound:" ids. A refusal
// on either leg stops the source itself, for both legs: the next search's
// task for that source, named without a leg, is not run.
func TestLegRefusalStopsTheSource(t *testing.T) {
	ctx := withDateSweep(context.Background())
	stopsOf(ctx).note(models.ProviderStatus{ID: "outbound:kiwi", Name: "outbound Kiwi", Status: models.StatusRateLimited, Error: "kiwi: HTTP 429"})
	var ran atomic.Int32
	tasks := []providerTask{{name: "kiwi", run: func(context.Context) providerOutcome {
		ran.Add(1)
		return providerOutcome{succeeded: true, status: models.ProviderStatus{ID: "kiwi", Name: "Kiwi", Status: models.StatusOK}}
	}}}
	out := runProviderTasks(ctx, tasks, 1, perProviderTimeout)
	if ran.Load() != 0 || out[0].status.Error == "" {
		t.Fatalf("Kiwi asked %d times after its outbound leg refused, status %+v; want 0 and the stop named", ran.Load(), out[0].status)
	}
}

// C: a stopped provider's own "not asked" row, seen before any refusal (days
// finish in any order), is never recorded as a refusal.
func TestStoppedRowIsNoNewRefusal(t *testing.T) {
	ctx := withDateSweep(context.Background())
	row := stoppedOutcome(sweepStop{key: "kiwi", provider: "Kiwi", reason: models.ReasonRateLimited, msg: "kiwi: HTTP 429"}).status
	stopsOf(ctx).note(row)
	if got := stopsOf(ctx).list(); len(got) != 0 {
		t.Fatalf("recorded %+v from a stop row, want nothing", got)
	}
}

// C: a round-trip sweep with one refusal names the source once, by its own
// name, never by a leg.
func TestRoundTripSweepNamesARefusalOnce(t *testing.T) {
	refusal := models.ProviderStatus{ID: "kiwi", Name: "Kiwi", Status: models.StatusRateLimited, Error: "kiwi: HTTP 429"}
	stubSweepDays(t, func(_ context.Context, date string) *models.FlightSearchResult {
		out, in := refusal, models.ProviderStatus{ID: "kiwi", Name: "Kiwi", Status: models.StatusOK, Results: 1}
		if date != "2027-03-01" {
			// What a stopped source reports on the later days, on both legs.
			out = stoppedOutcome(sweepStop{key: "kiwi", provider: "Kiwi", reason: models.ReasonRateLimited, msg: refusal.Error}).status
			in = out
		}
		statuses := append(prefixLegStatuses("outbound", []models.ProviderStatus{out}), prefixLegStatuses("inbound", []models.ProviderStatus{in})...)
		return &models.FlightSearchResult{Success: true, Count: 1, Flights: []models.FlightResult{{Price: 100, Currency: "EUR"}},
			ProviderStatuses: append(statuses, models.ProviderStatus{ID: "skiplagged", Name: "Skiplagged", Status: models.StatusOK, Results: 1})}
	})
	res, _ := SearchDates(context.Background(), "LIS", "AMS", DateSearchOptions{FromDate: "2027-03-01", ToDate: "2027-03-03", RoundTrip: true, Duration: 7})
	if strings.Count(res.Partial, "refused") != 1 || !strings.Contains(res.Partial, "Kiwi refused (") || strings.Contains(res.Partial, "outbound") || strings.Contains(res.Partial, "inbound") {
		t.Fatalf("partial %q: want Kiwi named once as refusing, by its own name", res.Partial)
	}
}

// A: a day counts once per provider, so two empty rows on one day do not
// stand in for a day the provider was not in.
func TestEmptyEveryDayCountsDaysNotRows(t *testing.T) {
	twice := &models.FlightSearchResult{ProviderStatuses: []models.ProviderStatus{kiwiEmpty, kiwiEmpty}}
	without := &models.FlightSearchResult{ProviderStatuses: []models.ProviderStatus{{ID: "skiplagged", Status: models.StatusOK}}}
	if got := emptyEveryDay([]sweepDay{{res: twice}, {res: without}}); len(got) != 0 {
		t.Fatalf("named %v, want none: Kiwi was missing on the second day", got)
	}
	// A round trip's Kiwi with no outbound flight but an inbound one did not
	// return no flights.
	legs := &models.FlightSearchResult{ProviderStatuses: append(prefixLegStatuses("outbound", []models.ProviderStatus{kiwiEmpty}),
		prefixLegStatuses("inbound", []models.ProviderStatus{{ID: "kiwi", Name: "Kiwi", Status: models.StatusOK, Results: 3}})...)}
	if got := emptyEveryDay([]sweepDay{{res: legs}}); len(got) != 0 {
		t.Fatalf("named %v, want none: Kiwi had inbound fares", got)
	}
	both := &models.FlightSearchResult{ProviderStatuses: append(prefixLegStatuses("outbound", []models.ProviderStatus{kiwiEmpty}),
		prefixLegStatuses("inbound", []models.ProviderStatus{kiwiEmpty})...)}
	if got := emptyEveryDay([]sweepDay{{res: both}}); len(got) != 1 || got[0] != "Kiwi" {
		t.Fatalf("named %v, want [Kiwi] once, by its own name", got)
	}
}

// D: a flight search starts a savings pass only when its caller asked for
// one; by default it starts none.
func TestSavingsPassRunsOnlyWhenAsked(t *testing.T) {
	var passes atomic.Int32
	withStubComposer(t, func(context.Context, HackComposeRequest) *models.HackSaving {
		passes.Add(1)
		return nil
	})
	attachFlightHackSaving(context.Background(), okFlightResult(), "LIS", "AMS", "2027-03-01", SearchOptions{})
	if n := passes.Load(); n != 0 {
		t.Fatalf("a search nobody asked savings for ran %d savings passes, want 0", n)
	}
	attachFlightHackSaving(searchctx.WantSavings(context.Background()), okFlightResult(), "LIS", "AMS", "2027-03-01", SearchOptions{})
	if n := passes.Load(); n != 1 {
		t.Fatalf("a search that asked for savings ran %d savings passes, want 1", n)
	}
}

// D: a sweep of several days, whose days each run the real savings gate,
// makes no savings searches.
func TestSearchDates_DaysRunNoSavingsPass(t *testing.T) {
	noKiwiWeeks(t)
	var days, passes atomic.Int32
	withStubComposer(t, func(context.Context, HackComposeRequest) *models.HackSaving {
		passes.Add(1)
		return nil
	})
	prev := searchDateFlights
	t.Cleanup(func() { searchDateFlights = prev })
	searchDateFlights = func(ctx context.Context, _ *batchexec.Client, o, d, date string, opts SearchOptions) (*models.FlightSearchResult, error) {
		days.Add(1)
		res := okFlightResult()
		attachFlightHackSaving(ctx, res, o, d, date, opts)
		return res, nil
	}
	if _, err := SearchDates(context.Background(), "LIS", "AMS", DateSearchOptions{FromDate: "2027-03-01", ToDate: "2027-03-03"}); err != nil {
		t.Fatalf("err = %v", err)
	}
	if days.Load() != 3 || passes.Load() != 0 {
		t.Fatalf("%d days ran %d savings passes, want 3 days and none", days.Load(), passes.Load())
	}
}
