package flights

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/batchexec"
	"github.com/MikkoParkkola/trvl/internal/models"
	"github.com/MikkoParkkola/trvl/internal/netguard"
)

// MIK-11523: the date views and the gated Google RPCs.

// DATES.1: the default date search (SearchCalendar, reached by `trvl dates`,
// the MCP dates tool, the trip optimizer and smart dates) is the per-day
// sweep: it never calls the gated calendar RPC, and its days skip Google.
func TestDefaultDateSearchIsTheSweep(t *testing.T) {
	dials := noNetwork(t)
	marked, days := sweepDays(t)
	res, err := SearchCalendar(context.Background(), "HEL", "BCN", CalendarOptions{FromDate: "2027-03-01", ToDate: "2027-03-03"})
	if err != nil || !res.Success {
		t.Fatalf("default date search failed: %+v, err %v", res, err)
	}
	if n := dials.Load(); n != 0 {
		t.Fatalf("default date search opened %d Google connections, want 0", n)
	}
	if days.Load() != 3 || marked.Load() != 3 || res.Note != dateSweepNote {
		t.Fatalf("default date search: %d of %d days swept with the marker, note %q; want the sweep", marked.Load(), days.Load(), res.Note)
	}
}

// DATES.5: --legacy and the default give the same result.
func TestLegacyDateSearchEqualsTheDefault(t *testing.T) {
	noNetwork(t)
	_, _ = sweepDays(t)
	def, err := SearchCalendar(context.Background(), "HEL", "BCN", CalendarOptions{FromDate: "2027-03-01", ToDate: "2027-03-02"})
	if err != nil {
		t.Fatalf("default date search: %v", err)
	}
	leg, err := SearchDates(context.Background(), "HEL", "BCN", DateSearchOptions{FromDate: "2027-03-01", ToDate: "2027-03-02"})
	if err != nil {
		t.Fatalf("legacy date search: %v", err)
	}
	if def.Count != leg.Count || def.Success != leg.Success || def.Note != leg.Note {
		t.Fatalf("default %+v and legacy %+v differ", def, leg)
	}
}

// DATES.6: a provider that refuses mid-sweep gets no request started for any
// later day of that sweep; other providers keep being asked.
func TestSweepStopsARefusingProvider(t *testing.T) {
	ctx := withDateSweep(context.Background())
	var kiwiAsked, otherAsked atomic.Int32
	for day := 1; day <= 31; day++ {
		date := "2027-03-" + twoDigits(day)
		tasks := []providerTask{
			{name: "kiwi-stop-test", run: func(context.Context) providerOutcome {
				kiwiAsked.Add(1)
				if day == 3 {
					// The error Kiwi's client returns for a 429 (kiwi.go).
					err := fmt.Errorf("kiwi: HTTP %d: %s: %w", 429, "Too Many Requests", models.ErrRateLimited)
					return providerOutcome{err: err, status: models.ProviderStatus{ID: "kiwi-stop-test", Name: "Kiwi", Status: models.ClassifyProviderError(err), Error: err.Error(), Reason: models.ReasonOf(err)}}
				}
				return providerOutcome{succeeded: true, status: models.ProviderStatus{ID: "kiwi-stop-test", Name: "Kiwi", Status: models.StatusOK}}
			}},
			{name: "other-stop-test", run: func(context.Context) providerOutcome {
				otherAsked.Add(1)
				return providerOutcome{succeeded: true, status: models.ProviderStatus{Name: "other-stop-test", Status: models.StatusOK}}
			}},
		}
		out := runProviderTasks(withSweepDay(ctx, date), tasks, 2, perProviderTimeout)
		if day > 3 && out[0].status.Error == "" {
			t.Fatalf("day %d: stopped provider reported %+v, want the stop named", day, out[0].status)
		}
	}
	if kiwiAsked.Load() != 3 || otherAsked.Load() != 31 {
		t.Fatalf("refusing provider asked %d times, other %d; want 3 and 31", kiwiAsked.Load(), otherAsked.Load())
	}
}

// DATES.6: a refusal that arrives while a task waits for its slot stops that
// task too: the stop is checked where the request starts.
func TestSweepStopIsCheckedWhereTheRequestStarts(t *testing.T) {
	ctx := withSweepDay(withDateSweep(context.Background()), "2027-03-02")
	var waitingRan atomic.Int32
	tasks := []providerTask{
		{name: "first-stop-test", run: func(context.Context) providerOutcome {
			// Another day's refusal from the waiting provider lands now.
			stopsOf(ctx).note(withSweepDay(ctx, "2027-03-01"), models.ProviderStatus{ID: "waiting-stop-test", Name: "Waiting", Status: models.StatusRateLimited, Reason: models.ReasonBlocked, Error: "HTTP 403"})
			return providerOutcome{succeeded: true, status: models.ProviderStatus{ID: "first-stop-test", Status: models.StatusOK}}
		}},
		{name: "waiting-stop-test", run: func(context.Context) providerOutcome {
			waitingRan.Add(1)
			return providerOutcome{succeeded: true}
		}},
	}
	out := runProviderTasks(ctx, tasks, 1, perProviderTimeout)
	if waitingRan.Load() != 0 || out[1].status.Error == "" {
		t.Fatalf("waiting provider ran %d times after its refusal, status %+v; want 0 and the stop named", waitingRan.Load(), out[1].status)
	}
}

// DATES.6: two sweeps never share a day's search, so each applies its own
// provider stops.
func TestTwoSweepsNeverShareADay(t *testing.T) {
	a, b := withDateSweep(context.Background()), withDateSweep(context.Background())
	opts := SearchOptions{Adults: 1}
	if flightQueryKey(a, nil, "HEL", "BCN", "2027-03-01", opts) == flightQueryKey(b, nil, "HEL", "BCN", "2027-03-01", opts) {
		t.Fatal("two sweeps share one search key for the same day")
	}
	first := flightQueryKey(a, nil, "HEL", "BCN", "2027-03-01", opts)
	if again := flightQueryKey(a, nil, "HEL", "BCN", "2027-03-01", opts); again != first {
		t.Fatal("one sweep's key for a day is not stable")
	}
}

// DATES.6: a shared search's pass context keeps the caller's sweep stop list
// and day, so a refusal it sees stops the caller's sweep, not a copy.
func TestPassContextKeepsTheSweepStops(t *testing.T) {
	caller := withSweepDay(withDateSweep(context.Background()), "2027-03-04")
	pass := withCallerFlags(caller, context.Background())
	if stopsOf(pass) != stopsOf(caller) || stopsOf(pass) == nil {
		t.Fatal("the pass context has a different stop list from the sweep that started it")
	}
	if d, _ := pass.Value(sweepDayKey{}).(string); d != "2027-03-04" {
		t.Fatalf("pass context day %q, want the caller's day", d)
	}
}

func twoDigits(n int) string { return string(rune('0'+n/10)) + string(rune('0'+n%10)) }

// DATES.3/4: a range with gaps names the days not searched and the days
// searched in part, with the failing provider; a gap never reads as "no fare".
func TestSweepNamesDaysNotFullySearched(t *testing.T) {
	stubSweepDays(t, func(_ context.Context, date string) *models.FlightSearchResult {
		kiwiFare := models.ProviderStatus{Name: "kiwi", Status: models.StatusOK, Results: 1}
		kiwiEmpty := models.ProviderStatus{Name: "kiwi", Status: models.StatusOK}
		kiwiDown := models.ProviderStatus{Name: "kiwi", Status: models.StatusError, Error: "kiwi: HTTP 500"}
		skipDown := models.ProviderStatus{Name: "skiplagged", Status: models.StatusError, Error: "skiplagged: HTTP 500"}
		skipFare := models.ProviderStatus{Name: "skiplagged", Status: models.StatusOK, Results: 1}
		fare := []models.FlightResult{{Price: 100, Currency: "EUR"}}
		switch date {
		case "2027-03-01":
			return &models.FlightSearchResult{Success: true, Count: 1, Flights: fare, ProviderStatuses: []models.ProviderStatus{kiwiFare, skipFare}}
		case "2027-03-02":
			return &models.FlightSearchResult{Success: true, Count: 1, Flights: fare, ProviderStatuses: []models.ProviderStatus{kiwiFare, skipDown}}
		case "2027-03-03":
			return &models.FlightSearchResult{Success: true, ProviderStatuses: []models.ProviderStatus{kiwiEmpty, skipDown}}
		}
		return &models.FlightSearchResult{Error: "every provider failed", ProviderStatuses: []models.ProviderStatus{kiwiDown, skipDown}}
	})
	res, err := SearchDates(context.Background(), "HEL", "BCN", DateSearchOptions{FromDate: "2027-03-01", ToDate: "2027-03-04"})
	if err != nil || !res.Success || res.Count != 2 {
		t.Fatalf("range with gaps: %+v, err %v; want a success with 2 priced days", res, err)
	}
	for _, want := range []string{"1 of 4 days not searched (2027-03-04)", "2 searched in part (2027-03-02, 2027-03-03)", "skiplagged: HTTP 500"} {
		if !strings.Contains(res.Partial, want) {
			t.Fatalf("partial %q lacks %q", res.Partial, want)
		}
	}
}

// DATES.3: every day answered, none priced, one provider failing: a failed
// search (row 1.6 of MIK-11488: part of the market answering "no fare" is not
// "nothing found"), and the range still names the day searched in part.
func TestSweepEmptyWithAFailingProviderIsFailed(t *testing.T) {
	stubSweepDays(t, func(context.Context, string) *models.FlightSearchResult {
		return &models.FlightSearchResult{Success: true, ProviderStatuses: []models.ProviderStatus{
			{Name: "kiwi", Status: models.StatusOK},
			{Name: "skiplagged", Status: models.StatusError, Error: "skiplagged: HTTP 500"},
		}}
	})
	res, err := SearchDates(context.Background(), "HEL", "BCN", DateSearchOptions{FromDate: "2027-03-01", ToDate: "2027-03-01"})
	if err != nil || res.Success || res.Error == "" || !strings.Contains(res.Partial, "1 searched in part (2027-03-01)") {
		t.Fatalf("empty range with a failing provider: %+v, err %v; want a failed search naming the day", res, err)
	}
}

// DATES.6: the range names a stopped provider once, with the reason.
func TestSweepNamesAStoppedProviderOnce(t *testing.T) {
	stubSweepDays(t, func(_ context.Context, date string) *models.FlightSearchResult {
		kiwi := models.ProviderStatus{ID: "kiwi", Name: "Kiwi", Status: models.StatusRateLimited, Reason: models.ReasonBlocked, Error: "HTTP 403"}
		if date != "2027-03-01" {
			kiwi = stoppedOutcome(sweepStop{key: "kiwi", provider: "Kiwi", date: "2027-03-01", reason: models.ReasonBlocked, msg: "HTTP 403"}).status
		}
		return &models.FlightSearchResult{Success: true, Count: 1, Flights: []models.FlightResult{{Price: 100, Currency: "EUR"}},
			ProviderStatuses: []models.ProviderStatus{kiwi, {Name: "skiplagged", Status: models.StatusOK, Results: 1}}}
	})
	res, _ := SearchDates(context.Background(), "HEL", "BCN", DateSearchOptions{FromDate: "2027-03-01", ToDate: "2027-03-05"})
	if strings.Count(res.Partial, "Kiwi") != 1 || !strings.Contains(res.Partial, "HTTP 403") {
		t.Fatalf("partial %q: want Kiwi named once with its reason", res.Partial)
	}
}

// DATES.4: a gap names its provider even when the provider's error text does
// not (a timeout or a circuit-breaker skip).
func TestSweepGapNamesTheProvider(t *testing.T) {
	stubSweepDays(t, func(context.Context, string) *models.FlightSearchResult {
		return &models.FlightSearchResult{Success: true, Count: 1, Flights: []models.FlightResult{{Price: 100, Currency: "EUR"}},
			ProviderStatuses: []models.ProviderStatus{
				{ID: "kiwi", Name: "Kiwi", Status: models.StatusTimeout, Error: "context deadline exceeded"},
				{ID: "skiplagged", Name: "Skiplagged", Status: models.StatusOK, Results: 1},
			}}
	})
	res, _ := SearchDates(context.Background(), "HEL", "BCN", DateSearchOptions{FromDate: "2027-03-01", ToDate: "2027-03-01"})
	if !strings.Contains(res.Partial, "Kiwi: context deadline exceeded") {
		t.Fatalf("partial %q: want the gap named as Kiwi's", res.Partial)
	}
}

// noNetwork routes every Google dial to a loopback proxy that refuses each
// tunnel and counts it, so a date-view test never reaches Google and can
// assert that nothing tried to. Both Google dials read the proxy environment
// on each call (batchexec dialRaw).
func noNetwork(t *testing.T) (dials *atomic.Int32) {
	t.Helper()
	dials = new(atomic.Int32)
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		dials.Add(1)
		w.WriteHeader(http.StatusForbidden)
	}))
	t.Cleanup(proxy.Close)
	for _, k := range []string{"HTTPS_PROXY", "https_proxy", "HTTP_PROXY", "http_proxy"} {
		t.Setenv(k, proxy.URL)
	}
	for _, k := range []string{"NO_PROXY", "no_proxy", netguard.AllowLocalEnv} {
		t.Setenv(k, "")
	}
	t.Setenv(netguard.AllowPrivateProxyEnv, "1")
	return dials
}

// stubSweepDays answers each day from answer and counts the days.
func stubSweepDays(t *testing.T, answer func(ctx context.Context, date string) *models.FlightSearchResult) {
	t.Helper()
	prev := searchDateFlights
	t.Cleanup(func() { searchDateFlights = prev })
	searchDateFlights = func(ctx context.Context, _ *batchexec.Client, _, _, date string, _ SearchOptions) (*models.FlightSearchResult, error) {
		return answer(ctx, date), nil
	}
}
