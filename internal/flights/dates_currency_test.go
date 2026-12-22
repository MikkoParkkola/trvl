package flights

// MIK-11523 interaction fixes (review of 1039 with 1038): the date sweep keeps
// the user's currency, and a day whose fares could not be converted says so.

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/batchexec"
	"github.com/MikkoParkkola/trvl/internal/models"
)

// A round-trip sweep asks every day in the currency the user named.
func TestSearchCalendar_RoundTripSweepCarriesTheRequestedCurrency(t *testing.T) {
	var mu sync.Mutex
	var seen []string
	prev := searchDateFlights
	t.Cleanup(func() { searchDateFlights = prev })
	searchDateFlights = func(_ context.Context, _ *batchexec.Client, _, _, _ string, o SearchOptions) (*models.FlightSearchResult, error) {
		mu.Lock()
		seen = append(seen, o.Currency)
		mu.Unlock()
		return &models.FlightSearchResult{
			Success:          true,
			Flights:          []models.FlightResult{{Price: 100, Currency: "USD"}},
			ProviderStatuses: []models.ProviderStatus{{ID: "kiwi", Status: models.StatusOK}},
		}, nil
	}
	res, err := SearchCalendar(context.Background(), "HEL", "LHR", CalendarOptions{
		FromDate: "2027-03-01", ToDate: "2027-03-02", TripLength: 7, RoundTrip: true, Currency: "USD",
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(seen) != 2 {
		t.Fatalf("days searched = %d, want 2", len(seen))
	}
	for _, cur := range seen {
		if cur != "USD" {
			t.Fatalf("a day was searched with currency %q, want USD", cur)
		}
	}
	for _, d := range res.Dates {
		if d.Currency != "USD" {
			t.Fatalf("date %s reported in %q, want USD", d.Date, d.Currency)
		}
	}
}

// A one-way sweep keeps the user's currency too: every day is searched with it,
// and the search converts each provider's prices to it.
func TestSearchCalendar_OneWaySweepCarriesTheRequestedCurrency(t *testing.T) {
	var mu sync.Mutex
	var seen []string
	prev := searchDateFlights
	t.Cleanup(func() { searchDateFlights = prev })
	searchDateFlights = func(_ context.Context, _ *batchexec.Client, _, _, _ string, o SearchOptions) (*models.FlightSearchResult, error) {
		mu.Lock()
		seen = append(seen, o.Currency)
		mu.Unlock()
		return &models.FlightSearchResult{Success: true, Flights: []models.FlightResult{{Price: 100, Currency: o.Currency}},
			ProviderStatuses: []models.ProviderStatus{{ID: "kiwi", Status: models.StatusOK}}}, nil
	}
	if _, err := SearchCalendar(context.Background(), "HEL", "LHR", CalendarOptions{FromDate: "2027-03-01", ToDate: "2027-03-02", Currency: "USD"}); err != nil {
		t.Fatal(err)
	}
	if len(seen) != 2 || seen[0] != "USD" || seen[1] != "USD" {
		t.Fatalf("one-way days were searched with currencies %v, want USD for both", seen)
	}
}

// A day with ranked fares and unconvertible ones is a priced day, not a failure:
// the unranked fares do not turn it into one.
func TestSearchDates_ARankedDayWithUnrankedFaresIsPriced(t *testing.T) {
	day := &models.FlightSearchResult{
		Success:       true,
		Flights:       []models.FlightResult{{Price: 120, Currency: "EUR"}},
		UnrankedFares: []models.FlightResult{{Price: 40, Currency: "USD"}},
		ProviderStatuses: []models.ProviderStatus{{ID: "roundtrip_composer", Status: models.StatusOK},
			{ID: "kiwi", Status: models.StatusOK}},
	}
	stubDays(t, map[string]*models.FlightSearchResult{"2027-03-01": day})
	res, err := SearchDates(context.Background(), "HEL", "LHR", DateSearchOptions{FromDate: "2027-03-01", ToDate: "2027-03-01"})
	if err != nil {
		t.Fatal(err)
	}
	if !res.Success || res.Count != 1 || res.Error != "" || strings.Contains(res.Partial, "not convertible") {
		t.Fatalf("a day with a ranked fare and an unranked one: %+v", res)
	}
}

// Only the composer's unconvertible-fares text turns an unranked-only day into
// that failure; another composer error keeps the day's ordinary reading.
func TestUnconvertedDayMatchesOnlyTheUnconvertibleText(t *testing.T) {
	unranked := []models.FlightResult{{Price: 40, Currency: "USD"}}
	other := &models.FlightSearchResult{Success: true, UnrankedFares: unranked,
		ProviderStatuses: []models.ProviderStatus{{ID: "roundtrip_composer", Status: models.StatusCheckedNoHit, Error: "no priced pairing (outbound priced options=0, inbound priced options=0)"}}}
	if f := unconvertedDay("2027-03-01", other); f != nil {
		t.Fatalf("another composer error was read as unconvertible fares: %+v", f)
	}
	same := &models.FlightSearchResult{Success: true, UnrankedFares: unranked,
		ProviderStatuses: []models.ProviderStatus{{ID: "roundtrip_composer", Status: models.StatusCheckedNoHit, Error: unconvertibleFares + "EUR: no exchange rate"}}}
	if f := unconvertedDay("2027-03-01", same); f == nil || f.transient {
		t.Fatalf("the unconvertible-fares text was not read as a failure: %+v", f)
	}
}

// refusedGoogleSweep runs the real round-trip composer for each day against a
// local server that refuses every request: the only fares are Skiplagged's
// stand-ins, in USD, and with no exchange rate they stay unranked.
func refusedGoogleSweep(t *testing.T) {
	t.Helper()
	stubRate(t, 0)
	usdStandIn(t, 3, 40)
	srv := httptest.NewServer(http.HandlerFunc(http.NotFound))
	t.Cleanup(srv.Close)
	prev := searchDateFlights
	t.Cleanup(func() { searchDateFlights = prev })
	searchDateFlights = func(ctx context.Context, _ *batchexec.Client, from, to, date string, o SearchOptions) (*models.FlightSearchResult, error) {
		o.afklmNewProvider = noAFKLM
		return SearchFlightsWithClient(ctx, batchexec.NewTestClient(srv.URL), from, to, date, o)
	}
}

// The composer says why nothing was ranked when fares exist but none could be
// converted: not "no priced pairing".
func TestRoundTripComposerNamesUnconvertibleFares(t *testing.T) {
	stubRate(t, 0)
	usdStandIn(t, 3, 40)
	res, err := savedPageRoundTrip(t, false)
	if err != nil {
		t.Fatal(err)
	}
	var composer *models.ProviderStatus
	for i := range res.ProviderStatuses {
		if res.ProviderStatuses[i].ID == "roundtrip_composer" {
			composer = &res.ProviderStatuses[i]
		}
	}
	if composer == nil {
		t.Fatal("no composer status")
	}
	if !strings.Contains(composer.Error, "fares found but not convertible to EUR: no exchange rate") || strings.Contains(composer.Error, "no priced pairing") {
		t.Fatalf("composer error %q", composer.Error)
	}
}

// A sweep whose days all hold only unconvertible fares fails with that reason
// and its date, and the range note names the date.
func TestSearchDates_AllUnconvertibleFaresIsNamedNotNoPairing(t *testing.T) {
	refusedGoogleSweep(t)
	res, err := SearchDates(context.Background(), "AMS", "BCN", DateSearchOptions{
		FromDate: "2027-04-08", ToDate: "2027-04-08", Duration: 7, RoundTrip: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.Success {
		t.Fatalf("no day was priced: want a failed search, got %+v", res)
	}
	for _, want := range []string{"2027-04-08", "fares found but not convertible to EUR: no exchange rate"} {
		if !strings.Contains(res.Error, want) {
			t.Fatalf("error %q lacks %q", res.Error, want)
		}
	}
	if strings.Contains(res.Error, "no priced pairing") {
		t.Fatalf("error blames the pairing: %q", res.Error)
	}
	if !strings.Contains(res.Partial, "2027-04-08") || !strings.Contains(res.Partial, "not convertible") {
		t.Fatalf("range note %q does not name the day and the reason", res.Partial)
	}
}
