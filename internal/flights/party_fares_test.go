package flights

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"golang.org/x/time/rate"

	"github.com/MikkoParkkola/trvl/internal/baggage"
	"github.com/MikkoParkkola/trvl/internal/batchexec"
	"github.com/MikkoParkkola/trvl/internal/flights/afklm"
	"github.com/MikkoParkkola/trvl/internal/models"
)

// MIK-11941: a flight price is the total for every traveller searched for.

const partyDay = "2026-07-07"

func partyServer(t *testing.T, body string) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	return srv.URL
}

// serveRyanair answers Ryanair searches with one fare for one person.
func serveRyanair(t *testing.T, price float64, currency string) {
	t.Helper()
	orig := ryanairURL()
	t.Cleanup(func() { ryanairBaseURL.Store(orig) })
	body := strings.Replace(ryanairFixture, `"value":17.99,"currencyCode":"EUR"`, fmt.Sprintf(`"value":%v,"currencyCode":%q`, price, currency), 1)
	ryanairBaseURL.Store(partyServer(t, body))
}

func TestPartyFares_OnePersonSourcesReturnTheTotal(t *testing.T) {
	saved := flightCurrencyConverter
	t.Cleanup(func() { flightCurrencyConverter = saved })
	flightCurrencyConverter = failFastRate // 1 USD = 1.2 EUR
	serveRyanair(t, 10, "USD")
	wizz := partyServer(t, `{"outboundFlights":[{"departureStation":"STN","arrivalStation":"BCN","departureDates":["2026-07-07T06:00:00"],"price":{"amount":10,"currencyCode":"USD"},"flightNumber":"2375"}]}`)

	merged := map[string]func(context.Context, *batchexec.Client, string, string, string, string, SearchOptions) providerOutcome{
		"ryanair": runRyanairProvider,
		"wizzair": runWizzairProvider,
	}
	for name, run := range merged {
		for adults, people := range map[int]float64{0: 1, 1: 1, 2: 2} {
			opts := SearchOptions{Adults: adults, RankingCurrency: "EUR", wizzHost: wizz}
			check := func(path string, rows []models.FlightResult, comparable float64) {
				t.Helper()
				if len(rows) != 1 {
					t.Fatalf("%s %s, %d adults: %d rows, want 1", name, path, adults, len(rows))
				}
				f := rows[0]
				if link := fmt.Sprintf("=%v&", people); !strings.Contains(f.BookingURL, "adults"+link) && !strings.Contains(f.BookingURL, "adultCount"+link) {
					t.Errorf("%s %s, %d adults: booking link %s", name, path, adults, f.BookingURL)
				}
				if f.OriginalPrice != 10*people || f.Price != 12*people || f.ComparablePrice != comparable {
					t.Errorf("%s %s, %d adults: original %v, price %v, comparable %v; want %v, %v, %v", name, path, adults,
						f.OriginalPrice, f.Price, f.ComparablePrice, 10*people, 12*people, comparable)
				}
			}

			direct, err := SearchProviders(t.Context(), []string{name}, "STN", "BCN", partyDay, opts)
			if err != nil {
				t.Fatalf("%s direct: %v", name, err)
			}
			check("direct", direct.Flights, 0) // no bag fee is added on this path

			out := run(t.Context(), batchexec.SharedClient(), "STN", "BCN", partyDay, "EUR", opts)
			rows, _ := mergeRankedFlights(t.Context(), nil, nil, nil, opts, newFareIntake(t.Context(), "EUR").take(out.flights))
			check("merged", rows, (12+15)*people)
		}
	}
}

func TestForParty_ScalesEveryMoneyField(t *testing.T) {
	rows := forParty([]models.FlightResult{{Price: 10, OriginalPrice: 9, ComparablePrice: 25}, {}}, 3)
	if f := rows[0]; f.Price != 30 || f.OriginalPrice != 27 || f.ComparablePrice != 75 {
		t.Errorf("row = %+v, want 30, 27, 75", f)
	}
	if f := rows[1]; f.Price != 0 || f.OriginalPrice != 0 || f.ComparablePrice != 0 {
		t.Errorf("unpriced row = %+v, want it left at 0", f)
	}
}

func TestPartyFares_TransaviaTakesTheAllPassengersField(t *testing.T) {
	t.Setenv("TRANSAVIA_API_KEY", "test")
	offer := `{"flightOffer":[{"outboundFlight":{"flightNumber":5131,"origin":"AMS","destination":"BCN","departureDateTime":"2026-07-07T06:00:00","arrivalDateTime":"2026-07-07T08:20:00"},%s"pricingInfoSummary":{%s"totalPriceOnePassenger":50,"currency":"EUR"}}]}`
	const all, total = `"totalPriceAllPassengers":93,`, `"price":{"total":77,"currency":"EUR"},`
	for _, c := range []struct {
		name, total, all string
		adults           int
		want             float64
	}{
		{"all-passengers field", "", all, 2, 93},
		{"one-passenger field only", "", "", 2, 100},
		{"price.total is never used for two", total, all, 2, 93},
		{"one adult as today", total, all, 1, 77},
		{"zero adults as one", "", all, 0, 50},
	} {
		host := partyServer(t, fmt.Sprintf(offer, c.total, c.all))
		rows, err := SearchTransavia(t.Context(), "AMS", "BCN", partyDay, "EUR", SearchOptions{Adults: c.adults, transaviaHost: host})
		if err != nil || len(rows) != 1 || rows[0].Price != c.want {
			t.Fatalf("%s: rows %+v, err %v; want one at %v", c.name, rows, err, c.want)
		}
		if link := fmt.Sprintf("adults=%d&", max(c.adults, 1)); !strings.Contains(rows[0].BookingURL, link) {
			t.Errorf("%s: booking link %s, want %s", c.name, rows[0].BookingURL, link)
		}
	}
}

// A source whose price for a party is not proven shows none, and says why.
func TestPartyFares_UnprovenSourcesAreSkippedForAParty(t *testing.T) {
	day := `"departureDateTime":"2026-07-07T06:00:00","arrivalDateTime":"2026-07-07T08:00:00"`
	host := partyServer(t, `{"flights":[{"flightNumber":"8001","departureAirport":"STN","arrivalAirport":"BCN",`+day+`,"fare":{"amount":40,"currencyCode":"EUR"},"lowestFare":40,"currencyCode":"EUR"}]}`)
	for _, env := range []string{"EASYJET_API_BASE", "VUELING_API_BASE", "NORWEGIAN_API_BASE"} {
		t.Setenv(env, host)
	}
	runs := map[string]func(context.Context, *batchexec.Client, string, string, string, string, SearchOptions) providerOutcome{
		"easyjet": runEasyjetProvider, "vueling": runVuelingProvider, "norwegian": runNorwegianProvider,
	}
	// Not eligible, so the skip never counts as an answer in the failure count.
	if o := (SearchOptions{Adults: 2}); easyjetEligibleOptions(o) || vuelingEligibleOptions(o) || norwegianEligibleOptions(o) {
		t.Error("a source that sits out a party search still counts as asked")
	}
	for name, run := range runs {
		two := run(t.Context(), batchexec.SharedClient(), "STN", "BCN", partyDay, "EUR", SearchOptions{Adults: 2})
		if len(two.flights) != 0 || two.status.Status != models.StatusSkipped || !strings.Contains(two.status.Error, "one traveller") {
			t.Errorf("%s merged, 2 adults: %d rows, status %+v; want a skip that says why", name, len(two.flights), two.status)
		}
		if _, err := SearchLowCostCarrier(t.Context(), name, "STN", "BCN", partyDay, SearchOptions{Adults: 2}); err == nil || !strings.Contains(err.Error(), "one traveller") {
			t.Errorf("%s direct, 2 adults: err = %v, want the reason", name, err)
		}
		one := run(t.Context(), batchexec.SharedClient(), "STN", "BCN", partyDay, "EUR", SearchOptions{Adults: 1})
		if len(one.flights) != 1 || one.flights[0].Price != 40 {
			t.Errorf("%s, 1 adult: rows %+v, status %+v; want one at 40", name, one.flights, one.status)
		}
	}
}

func TestPartyFares_AFKLMIsSkippedForAParty(t *testing.T) {
	asked := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		asked = true
		_, _ = w.Write([]byte(`{}`))
	}))
	defer srv.Close()
	client, err := afklm.NewClient(t.Context(), afklm.ClientOptions{BaseURL: srv.URL, Credential: "test", CacheDir: t.TempDir(), Limiter: rate.NewLimiter(rate.Inf, 1)})
	if err != nil {
		t.Fatal(err)
	}
	opts := SearchOptions{Adults: 2, afklmNewProvider: func() (*afklm.AFKLMProvider, error) { return afklm.NewProviderWithClient(client), nil }}
	rows, st := searchAFKLMNativeRoundTrip(t.Context(), "AMS", "BCN", partyDay, "2026-07-14", opts)
	if asked || len(rows) != 0 || len(st) != 1 || st[0].Status != models.StatusSkipped || !strings.Contains(st[0].Error, "one traveller") {
		t.Errorf("default merge, 2 adults: asked %v, rows %d, status %+v; want a skip that says why", asked, len(rows), st)
	}
	t.Setenv("AFKLM_KEY", "")
	t.Setenv("AFKLM_OP_REF", "")
	t.Setenv("AFKLM_KEYCHAIN_SERVICE", "trvl-test-no-such-item")
	if _, err := SearchAFKLM(t.Context(), "AMS", "BCN", partyDay, SearchOptions{Adults: 2}); err == nil || !strings.Contains(err.Error(), "one traveller") {
		t.Errorf("--provider afklm, 2 adults: err = %v, want the reason", err)
	}
}

func TestPartyFares_MergedListRanksTotals(t *testing.T) {
	serveRyanair(t, 60, "EUR")
	opts := SearchOptions{Adults: 2}
	skiplagged, err := parseSkiplaggedFlights([]byte(`{"flights":[{"price":{"amount":100,"currency":"EUR"}}]}`))
	if err != nil {
		t.Fatal(err)
	}
	fr := runRyanairProvider(t.Context(), batchexec.SharedClient(), "STN", "BCN", partyDay, "EUR", opts)
	rows, _ := mergeRankedFlights(t.Context(), nil, nil, skiplagged, opts, fr.flights)
	if len(rows) != 2 || rows[0].Provider != "skiplagged" || rows[0].Price != 100 {
		t.Fatalf("rows = %+v, want Skiplagged first at its own total of 100", rows)
	}
}

func TestAllInCostIn_CountsTheBagFeeForEveryTraveller(t *testing.T) {
	for party, want := range map[int]float64{0: 215, 1: 215, 2: 230} {
		if allIn, _, ok := AllInCostIn(t.Context(), 200, "EUR", "FR", baggage.FareBags{}, false, true, nil, party); !ok || allIn != want {
			t.Errorf("party %d: all-in = %v, ok = %v, want %v", party, allIn, ok, want)
		}
	}
}

func TestAllInCostIn_BagTextMatchesTheTotal(t *testing.T) {
	saved := flightCurrencyConverter
	t.Cleanup(func() { flightCurrencyConverter = saved })
	flightCurrencyConverter = func(_ context.Context, amount float64, _, to string) (float64, string) { return amount * 2, to }
	for currency, want := range map[string]string{"EUR": "+€30 carry-on", "USD": "+USD 60 carry-on"} {
		if _, text, _ := AllInCostIn(t.Context(), 200, currency, "FR", baggage.FareBags{}, false, true, nil, 2); text != want {
			t.Errorf("%s, party of 2: bag text %q, want %q", currency, text, want)
		}
	}
}

func TestSearchDates_ADayCostsTheTotalForTheParty(t *testing.T) {
	saved := searchDateFlights
	t.Cleanup(func() { searchDateFlights = saved })
	searchDateFlights = func(_ context.Context, _ *batchexec.Client, _, _, _ string, o SearchOptions) (*models.FlightSearchResult, error) {
		return &models.FlightSearchResult{Success: true, Count: 1, Flights: []models.FlightResult{{Price: 60 * float64(o.Adults), Currency: "EUR"}}}, nil
	}
	res, err := SearchDates(t.Context(), "STN", "BCN", DateSearchOptions{FromDate: partyDay, ToDate: partyDay, Adults: 2})
	if err != nil || len(res.Dates) != 1 || res.Dates[0].Price != 120 {
		t.Fatalf("res = %+v, err = %v; want one day at 120", res, err)
	}
}

// MIK-11944: a day keeps its fare's airline, so its bag fee can be added.
func TestSearchDates_ADayKeepsItsAirline(t *testing.T) {
	saved := searchDateFlights
	t.Cleanup(func() { searchDateFlights = saved })
	searchDateFlights = func(context.Context, *batchexec.Client, string, string, string, SearchOptions) (*models.FlightSearchResult, error) {
		return &models.FlightSearchResult{Success: true, Count: 2, Flights: []models.FlightResult{
			{Price: 90, Currency: "EUR", Legs: []models.FlightLeg{{Airline: "Finnair", AirlineCode: "AY"}}},
			{Price: 60, Currency: "EUR", Legs: []models.FlightLeg{{Airline: "Ryanair", AirlineCode: "FR"}, {Airline: "Finnair", AirlineCode: "AY"}}},
		}}, nil
	}
	res, err := SearchDates(t.Context(), "STN", "BCN", DateSearchOptions{FromDate: partyDay, ToDate: partyDay, Adults: 1})
	if err != nil || len(res.Dates) != 1 || res.Dates[0].AirlineCode != "FR" || res.Dates[0].Airline != "Ryanair" {
		t.Fatalf("res = %+v, err = %v; want one day with Ryanair", res, err)
	}
}
