package flights

// MIK-11488 RT.2: a round trip ranks every fare in one currency. A fare it
// cannot convert is never paired, summed or ranked; it is shown apart, in
// unranked_fares.

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/batchexec"
	"github.com/MikkoParkkola/trvl/internal/models"
)

// stubRate lets the converter turn USD into EUR at rate; any other pair, or
// rate 0, has no rate and comes back unchanged in its own currency.
func stubRate(t *testing.T, rate float64) {
	t.Helper()
	prev := flightCurrencyConverter
	t.Cleanup(func() { flightCurrencyConverter = prev })
	flightCurrencyConverter = func(_ context.Context, amount float64, from, to string) (float64, string) {
		if rate > 0 && from == "USD" && to == "EUR" {
			return amount * rate, to
		}
		return amount, from
	}
}

// standInLegs is a plausible AMS-BCN return on the saved page's dates.
func standInLegs() []models.FlightLeg {
	leg := func(from, to, day, dep, arr, dir string) models.FlightLeg {
		return models.FlightLeg{DepartureAirport: models.AirportInfo{Code: from}, ArrivalAirport: models.AirportInfo{Code: to},
			DepartureTime: day + "T" + dep, ArrivalTime: day + "T" + arr, Direction: dir}
	}
	return []models.FlightLeg{
		leg("AMS", "BCN", "2027-04-08", "07:00", "09:20", "outbound"),
		leg("BCN", "AMS", "2027-04-15", "18:00", "20:20", "inbound"),
	}
}

// usdStandIn makes Skiplagged's native round trip answer n USD fares, the
// first at base and each 3 dearer, with a ComparablePrice 10 above Price.
func usdStandIn(t *testing.T, n int, base float64) {
	t.Helper()
	orig := searchSkiplaggedNativeRT
	searchSkiplaggedNativeRT = func(_ context.Context, _ *batchexec.Client, from, to, out, back string, _ SearchOptions, cur string) ([]models.FlightResult, []models.ProviderStatus) {
		fares := make([]models.FlightResult, n)
		for i := range fares {
			p := base + 3*float64(i)
			fares[i] = models.FlightResult{Price: p, ComparablePrice: p + 10, Currency: "USD", Provider: "skiplagged",
				Stops: 1, FareType: "round_trip", Legs: standInLegs()}
		}
		ok := models.ProviderStatus{ID: "native_roundtrip:skiplagged", Name: "Skiplagged stand-in", Status: models.StatusOK, Results: n}
		return fares, []models.ProviderStatus{ok}
	}
	t.Cleanup(func() { searchSkiplaggedNativeRT = orig })
}

// savedPageRoundTrip runs AMS-BCN 8 to 15 April 2027 offline. With page set,
// Google answers the saved EUR round-trip page; without, every request is
// refused with 404.
func savedPageRoundTrip(t *testing.T, page bool) (*models.FlightSearchResult, error) {
	t.Helper()
	var body []byte
	if page {
		b, err := os.ReadFile("../batchexec/testdata/google_flights_page_ams_bcn_rt.html")
		if err != nil {
			t.Fatal(err)
		}
		body = b
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if body == nil || r.URL.Path != "/travel/flights" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write(body)
	}))
	t.Cleanup(srv.Close)
	opts := SearchOptions{ReturnDate: "2027-04-15", afklmNewProvider: noAFKLM}
	return SearchFlightsWithClient(WithGoogleGrant(t.Context()), batchexec.NewTestClient(srv.URL), "AMS", "BCN", "2027-04-08", opts)
}

// With a rate, the USD stand-ins are converted, ComparablePrice too, and
// rank against Google's EUR rows by their real worth: at 100 EUR a dollar
// every Google row is cheaper, so none is pushed out by a smaller number.
func TestRoundTripRanksInOneCurrency(t *testing.T) {
	stubRate(t, 100)
	usdStandIn(t, 12, 40)
	res, err := savedPageRoundTrip(t, true)
	if err != nil {
		t.Fatal(err)
	}
	seenSkiplagged := false
	for _, f := range res.Flights {
		if f.Currency != "EUR" {
			t.Fatalf("row in %q, want every row in EUR: %+v", f.Currency, f)
		}
		switch f.Provider {
		case "skiplagged":
			seenSkiplagged = true
			if f.ComparablePrice != f.Price+1000 {
				t.Fatalf("ComparablePrice %v not converted with Price %v", f.ComparablePrice, f.Price)
			}
		case googleProvider:
			if seenSkiplagged {
				t.Fatalf("a 4000 EUR stand-in ranks above a Google row: %+v", res.Flights)
			}
		}
	}
	if countProvider(res.Flights, googleProvider) == 0 || len(res.UnrankedFares) != 0 {
		t.Fatalf("google rows %d, unranked %d; want Google rows and none unranked",
			countProvider(res.Flights, googleProvider), len(res.UnrankedFares))
	}
}

// At 2 EUR a dollar the 40 USD stand-ins (80 EUR) beat Google's rows and are
// shown converted, their all-in price converted with the same rate.
func TestRoundTripShowsConvertedFares(t *testing.T) {
	stubRate(t, 2)
	usdStandIn(t, 12, 40)
	res, err := savedPageRoundTrip(t, true)
	if err != nil {
		t.Fatal(err)
	}
	shown := 0
	for _, f := range res.Flights {
		if f.Provider != "skiplagged" {
			continue
		}
		shown++
		if f.Currency != "EUR" || f.ComparablePrice != f.Price+20 {
			t.Fatalf("stand-in shown as %v %s, all-in %v; want EUR and all-in = price + 20", f.Price, f.Currency, f.ComparablePrice)
		}
	}
	if shown == 0 {
		t.Fatalf("no converted stand-in shown: %+v", res.Flights)
	}
}

// composerHint is the round-trip composer status's hint.
func composerHint(res *models.FlightSearchResult) string {
	for _, st := range res.ProviderStatuses {
		if st.ID == "roundtrip_composer" {
			return st.FixHint
		}
	}
	return ""
}

// With no rate, a USD fare is never ranked against EUR ones: it is left out
// of the table and shown apart, at most 5 of one currency, and the hint
// says so and counts the rest as left out.
func TestRoundTripNoRateLeavesFaresUnranked(t *testing.T) {
	stubRate(t, 0)
	usdStandIn(t, 12, 40)
	res, err := savedPageRoundTrip(t, true)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range res.Flights {
		if f.Currency != "EUR" || f.Provider == "skiplagged" {
			t.Fatalf("an unconverted fare reached the ranked table: %+v", f)
		}
	}
	if len(res.UnrankedFares) != 5 {
		t.Fatalf("unranked fares %d, want 5 (the per-currency limit)", len(res.UnrankedFares))
	}
	for i, f := range res.UnrankedFares {
		if f.Currency != "USD" || f.Price != 40+3*float64(i) {
			t.Fatalf("unranked fare %d = %v %s, want the cheapest USD fares in order", i, f.Price, f.Currency)
		}
	}
	hint := composerHint(res)
	for _, want := range []string{"not converted, not compared", "skiplagged 7 of 12 (beyond the unranked list's limit 7)"} {
		if !strings.Contains(hint, want) {
			t.Fatalf("composer hint %q lacks %q", hint, want)
		}
	}
	if strings.Contains(hint, causeUnexplained) {
		t.Fatalf("a row left out with no cause recorded: %q", hint)
	}
}

// Google refused and the only fares left have no rate: the search is a
// partial success that shows them, not a failure.
func TestRoundTripUnrankedOnlyIsNotAFailure(t *testing.T) {
	stubRate(t, 0)
	usdStandIn(t, 3, 40)
	res, err := savedPageRoundTrip(t, false)
	if err != nil {
		t.Fatalf("round trip with 3 unranked fares failed: %v", err)
	}
	if !res.Success || len(res.Flights) != 0 || len(res.UnrankedFares) != 3 {
		t.Fatalf("success %v, ranked %d, unranked %d; want true, 0, 3", res.Success, len(res.Flights), len(res.UnrankedFares))
	}
}

// roundTripIngest converts on copies, Price and ComparablePrice with one
// rate, and sends a fare with no rate or no currency to the unranked list.
func TestRoundTripIngest(t *testing.T) {
	stubRate(t, 2)
	in := []models.FlightResult{
		{Provider: "kiwi", Price: 100, Currency: "EUR"},
		{Provider: "skiplagged", Price: 50, ComparablePrice: 60, Currency: "USD"},
		{Provider: "kiwi", Price: 70, Currency: "GBP"},
		{Provider: "afklm", Price: 80},
	}
	ledger := rowLedger{}
	ranked, unranked := roundTripIngest(t.Context(), ledger, in, "EUR", "native")
	if len(ranked) != 2 || len(unranked) != 2 {
		t.Fatalf("ranked %d unranked %d, want 2 and 2", len(ranked), len(unranked))
	}
	if usd := ranked[1]; usd.Price != 100 || usd.ComparablePrice != 120 || usd.Currency != "EUR" {
		t.Fatalf("converted fare %+v, want 100 EUR, comparable 120", usd)
	}
	if in[1].Price != 50 || in[1].Currency != "USD" {
		t.Fatalf("the caller's row was changed: %+v", in[1])
	}
	if unranked[0].Currency != "GBP" || unranked[1].Currency != "" {
		t.Fatalf("unranked %+v, want the GBP and the no-currency fare", unranked)
	}
	if len(ledger) != 4 || len(ranked[0].SourceRows) != 1 {
		t.Fatalf("ledger %v, ranked ids %v; want 4 rows each with its id", ledger, ranked[0].SourceRows)
	}
}

// The unranked section: at most 5 of a currency and 10 in all, ordered by
// currency code, then price.
func TestUnrankedSection(t *testing.T) {
	var rows []models.FlightResult
	for i := 7; i > 0; i-- {
		rows = append(rows, models.FlightResult{Price: float64(i), Currency: "USD"}, models.FlightResult{Price: float64(i), Currency: "GBP"},
			models.FlightResult{Price: float64(i), Currency: "CHF"})
	}
	got := unrankedSection(rows)
	if len(got) != 10 {
		t.Fatalf("section has %d fares, want 10", len(got))
	}
	for i, f := range got {
		want := models.FlightResult{Price: float64(i%5 + 1), Currency: "CHF"}
		if i >= 5 {
			want.Currency = "GBP"
		}
		if f.Price != want.Price || f.Currency != want.Currency {
			t.Fatalf("fare %d = %v %s, want %v %s", i, f.Price, f.Currency, want.Price, want.Currency)
		}
	}
}

// A leg reused by two pairs is one row shown; a source with rows not shown
// is named with its distinct counts.
func TestRowLedgerCountsEachRowOnce(t *testing.T) {
	ledger := rowLedger{"kiwi#outbound#0": "kiwi", "kiwi#outbound#1": "kiwi", "kiwi#inbound#0": "kiwi",
		"google_flights#native#0": googleProvider, "google_flights#native#1": googleProvider, "google_flights#native#2": googleProvider}
	shown := []models.FlightResult{
		{SourceRows: []string{"kiwi#outbound#0", "kiwi#inbound#0"}},
		{SourceRows: []string{"kiwi#outbound#1", "kiwi#inbound#0"}},
		{SourceRows: []string{"google_flights#native#0"}},
	}
	causes := rowCauses{}
	causes.mark([]models.FlightResult{{SourceRows: []string{"google_flights#native#1"}}}, causeCap)
	causes.mark([]models.FlightResult{{SourceRows: []string{"google_flights#native#2"}}}, reasonStopsContradictLegs)
	// A later mark never overwrites the first cause.
	causes.mark([]models.FlightResult{{SourceRows: []string{"google_flights#native#1"}}}, reasonLegTimes)
	note := ledger.leftOutNote(causes, shown)
	want := "google_flights 2 of 3 (beyond the 12-row cap 1, stops_contradict_legs 1)"
	if !strings.Contains(note, want) || strings.Contains(note, "kiwi") {
		t.Fatalf("note %q, want %q and no kiwi", note, want)
	}
}

// Every row left out carries its cause: a leg row that is in no pair shown
// reads "not paired", and markDrops names the rule that removed a row.
func TestRowCausesNameTheRule(t *testing.T) {
	ledger := rowLedger{"kiwi#native#0": "kiwi", "kiwi#outbound#0": "kiwi"}
	leg := func(from, to, dep, arr, dir string) models.FlightLeg {
		return models.FlightLeg{DepartureAirport: models.AirportInfo{Code: from}, ArrivalAirport: models.AirportInfo{Code: to},
			DepartureTime: dep, ArrivalTime: arr, Direction: dir}
	}
	// Kiwi's shape: Stops counts the outbound only, the return has a connection.
	kiwi := models.FlightResult{Provider: "kiwi", Price: 150, Currency: "EUR", SourceRows: []string{"kiwi#native#0"},
		Legs: []models.FlightLeg{
			leg("AMS", "BCN", "2027-02-20T07:00", "2027-02-20T09:20", "outbound"),
			leg("BCN", "MAD", "2027-02-27T10:00", "2027-02-27T11:20", "inbound"),
			leg("MAD", "AMS", "2027-02-27T13:00", "2027-02-27T15:40", "inbound"),
		}}
	causes := rowCauses{}
	causes.markDrops([]models.FlightResult{kiwi}, "AMS", "BCN", "2027-02-27")
	note := ledger.leftOutNote(causes)
	want := "kiwi 2 of 2 (not paired 1, stops_contradict_legs 1)"
	if !strings.Contains(note, want) {
		t.Fatalf("note %q, want %q", note, want)
	}
}

// A pair carries both legs' row ids, and a leg with a ComparablePrice but no
// Price is never paired.
func TestPairingNeedsAPriceAndKeepsLegIDs(t *testing.T) {
	out := []models.FlightResult{
		{Price: 0, ComparablePrice: 5, Currency: "EUR", SourceRows: []string{"a#outbound#0"}},
		{Price: 40, Currency: "EUR", SourceRows: []string{"a#outbound#1"}},
	}
	in := []models.FlightResult{{Price: 30, ComparablePrice: 45, Currency: "EUR", SourceRows: []string{"b#inbound#0"}}}
	pairs := composeAllRoundTrips(out, in, SearchOptions{})
	if len(pairs) != 1 || pairs[0].Price != 70 || pairs[0].ComparablePrice != 85 {
		t.Fatalf("pairs %+v, want one at 70, all-in 85", pairs)
	}
	if got := strings.Join(pairs[0].SourceRows, ","); got != "a#outbound#1,b#inbound#0" {
		t.Fatalf("pair row ids %q", got)
	}
}
