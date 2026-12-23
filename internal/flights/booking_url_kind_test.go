package flights

import (
	"context"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/batchexec"
	"github.com/MikkoParkkola/trvl/internal/models"
)

// Every public flight search path labels its links. Each case runs a real path
// offline and requires a kind on every flight that has a link.
func requireKinds(t *testing.T, name string, res *models.FlightSearchResult, err error) {
	t.Helper()
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	links := 0
	for _, f := range append(append([]models.FlightResult(nil), res.Flights...), res.UnrankedFares...) {
		if f.BookingURL == "" {
			continue
		}
		links++
		if f.BookingURLKind == "" {
			t.Errorf("%s: flight %s %s has a link but no kind", name, f.Provider, f.BookingURL)
		}
	}
	if links == 0 {
		t.Fatalf("%s: no flight carried a link; the test proves nothing", name)
	}
}

func TestSearchFlightsPathsLabelTheirLinks(t *testing.T) {
	body := makeFlightResponseBody(t)
	ts := flightsTestServer(t, 200, body)
	defer ts.Close()
	client := batchexec.NewTestClient(ts.URL)

	t.Run("one way default merge", func(t *testing.T) {
		res, err := SearchFlightsWithClient(WithGoogleGrant(t.Context()), client, "HEL", "NRT", "2026-06-15", SearchOptions{})
		requireKinds(t, "one way", res, err)
		for _, f := range res.Flights {
			if f.Provider == "google_flights" && f.BookingURLKind != models.BookingURLSearch {
				t.Errorf("a Google Flights link is a search page, got %q", f.BookingURLKind)
			}
		}
	})
	t.Run("round trip composed", func(t *testing.T) {
		rt := roundTripTestServer(t)
		defer rt.Close()
		// The synthetic page carries no currency, so its fare is shown apart,
		// unranked (MIK-11488 RT.2); requireKinds checks those links too.
		res, err := SearchFlightsWithClient(WithGoogleGrant(t.Context()), batchexec.NewTestClient(rt.URL), "HEL", "NRT", "2026-06-15", SearchOptions{ReturnDate: "2026-06-22"})
		requireKinds(t, "round trip", res, err)
	})
}

// The multi-airport path merges per-pair searches; each must come out labelled.
func TestSearchMultiAirportLabelsLinks(t *testing.T) {
	override := func(_ context.Context, o, d, date string, _ SearchOptions) (*models.FlightSearchResult, error) {
		return &models.FlightSearchResult{Success: true, Count: 1, Flights: []models.FlightResult{
			{Provider: "ryanair", Price: 20, Currency: "EUR", BookingURL: "https://www.ryanair.com/gb/en/trip/flights/select?dateOut=" + date + "&originIata=" + o},
		}}, nil
	}
	res, err := SearchMultiAirport(t.Context(), []string{"HEL", "TLL"}, []string{"BCN"}, "2027-03-01", SearchOptions{SearchOverride: override})
	requireKinds(t, "multi airport", res, err)
}

// A low-cost carrier searched on its own comes out labelled.
func TestSearchLowCostCarrierLabelsLinks(t *testing.T) {
	orig := lccRegistry["ryanair"]
	t.Cleanup(func() { lccRegistry["ryanair"] = orig })
	lccRegistry["ryanair"] = struct {
		name   string
		search lccSearcher
	}{"Ryanair", func(_ context.Context, o, d, date, _ string, _ SearchOptions) ([]models.FlightResult, error) {
		return []models.FlightResult{{Provider: "ryanair", Price: 20, Currency: "EUR",
			BookingURL: "https://www.ryanair.com/gb/en/trip/flights/select?dateOut=" + date + "&originIata=" + o}}, nil
	}}
	res, err := SearchLowCostCarrier(t.Context(), "ryanair", "HEL", "BCN", "2027-03-01", SearchOptions{})
	requireKinds(t, "low-cost carrier", res, err)
	if res.Flights[0].BookingURLKind != models.BookingURLSearch {
		t.Errorf("a ryanair route-and-date page is a search, got %q", res.Flights[0].BookingURLKind)
	}
}

// The explicit provider list labels both its merged and its single-provider result.
func TestSearchProvidersLabelsLinks(t *testing.T) {
	orig := soloSearch
	t.Cleanup(func() { soloSearch = orig })
	soloSearch = func(_ context.Context, name, o, _, date string, _ SearchOptions) (*models.FlightSearchResult, error) {
		return &models.FlightSearchResult{Success: true, Count: 1, Flights: []models.FlightResult{
			{Provider: name, Price: 20, Currency: "EUR", BookingURL: "https://www.ryanair.com/gb/en/trip/flights/select?dateOut=" + date + "&originIata=" + o},
		}}, nil
	}
	for _, names := range [][]string{{"ryanair"}, {"ryanair", "wizzair"}} {
		res, err := SearchProviders(t.Context(), names, "HEL", "BCN", "2027-03-01", SearchOptions{ProviderTimeout: 2e9})
		requireKinds(t, "provider list "+names[0], res, err)
	}
}

// MIK-11197: the shared policy step every surface runs also labels each link.
func TestApplySharedFlightPolicy_LabelsBookingLinks(t *testing.T) {
	res := &models.FlightSearchResult{Success: true, Flights: []models.FlightResult{
		{Provider: "ryanair", Price: 30, Currency: "EUR", BookingURL: "https://www.ryanair.com/gb/en/trip/flights/select?dateOut=2027-03-01"},
		{Provider: "skiplagged", Price: 40, Currency: "EUR", BookingURL: "https://skiplagged.com/x"},
		{Provider: "kiwi", Price: 50, Currency: "EUR"},
	}}
	ApplySharedFlightPolicy(t.Context(), res, nil, false)
	want := []models.BookingURLKind{models.BookingURLSearch, models.BookingURLUnknown, ""}
	for i, f := range res.Flights {
		if f.BookingURLKind != want[i] {
			t.Errorf("flight %d (%s) kind = %q, want %q", i, f.Provider, f.BookingURLKind, want[i])
		}
	}
}
