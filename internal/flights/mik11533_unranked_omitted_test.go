package flights

import (
	"context"
	"strings"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/batchexec"
	"github.com/MikkoParkkola/trvl/internal/models"
)

// A named provider's fares are held to the same plausibility rules as the
// default search's: a fare flying the wrong way is not shown, ranked or apart.
func TestMIK11533_NamedProviderFaresAreHeldToThePlausibilityRules(t *testing.T) {
	saved, savedConv := soloSearch, flightCurrencyConverter
	t.Cleanup(func() { soloSearch, flightCurrencyConverter = saved, savedConv })
	flightCurrencyConverter = func(_ context.Context, amount float64, from, _ string) (float64, string) { return amount, from }
	wrongWay := models.FlightResult{Price: 80, Currency: "EUR", Legs: []models.FlightLeg{{
		DepartureAirport: models.AirportInfo{Code: "LIS"}, ArrivalAirport: models.AirportInfo{Code: "AMS"},
		DepartureTime: "2027-04-02T07:00", ArrivalTime: "2027-04-02T09:20",
	}}}
	wrongWayApart := wrongWay
	wrongWayApart.Currency = "XYZ" // no rate: it would be listed apart
	right := models.FlightResult{Price: 100, Currency: "EUR", Legs: []models.FlightLeg{{
		DepartureAirport: models.AirportInfo{Code: "AMS"}, ArrivalAirport: models.AirportInfo{Code: "LIS"},
		DepartureTime: "2027-04-02T07:00", ArrivalTime: "2027-04-02T09:20",
	}}}
	soloSearch = func(_ context.Context, provider, _, _, _ string, _ SearchOptions) (*models.FlightSearchResult, error) {
		rows := []models.FlightResult{wrongWay, wrongWayApart, right}
		return &models.FlightSearchResult{Success: true, Count: len(rows), Flights: rows}, nil
	}
	answer, err := SearchProviders(t.Context(), []string{"easyjet", "vueling"}, "AMS", "LIS", "2027-04-02", SearchOptions{Currency: "EUR"})
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range append(append([]models.FlightResult{}, answer.Flights...), answer.UnrankedFares...) {
		if f.Legs[0].DepartureAirport.Code == "LIS" {
			t.Errorf("a LIS-to-AMS fare of %.0f %s is shown on an AMS-to-LIS search", f.Price, f.Currency)
		}
	}
	if len(answer.Flights) != 2 { // the right fare, once per provider
		t.Errorf("flights = %d, want the plausible fare from each provider", len(answer.Flights))
	}
}

// The list of fares shown apart is bounded (5 per currency, 10 in all); what it
// leaves out is counted, so a long list is not read as the whole of it.
func TestMIK11533_UnrankedOmittedIsCounted(t *testing.T) {
	saved, savedConv := soloSearch, flightCurrencyConverter
	t.Cleanup(func() { soloSearch, flightCurrencyConverter = saved, savedConv })
	flightCurrencyConverter = func(_ context.Context, amount float64, from, _ string) (float64, string) {
		return amount, from // no rate for anything
	}
	soloSearch = func(_ context.Context, provider, _, _, _ string, _ SearchOptions) (*models.FlightSearchResult, error) {
		if provider != "vueling" {
			return &models.FlightSearchResult{Success: true, Count: 1, Flights: []models.FlightResult{{Price: 100, Currency: "EUR"}}}, nil
		}
		var rows []models.FlightResult
		for i := range 7 {
			rows = append(rows, models.FlightResult{Price: float64(50 + i), Currency: "XYZ"}) // no rate to EUR
		}
		return &models.FlightSearchResult{Success: true, Count: len(rows), Flights: rows}, nil
	}
	answer, err := SearchProviders(t.Context(), []string{"easyjet", "vueling"}, "AMS", "LIS", "2027-04-02", SearchOptions{Currency: "EUR"})
	if err != nil {
		t.Fatal(err)
	}
	if len(answer.UnrankedFares) != 5 || answer.UnrankedOmitted != 2 {
		t.Errorf("unranked shown = %d, omitted = %d, want 5 shown (the limit per currency) and 2 omitted", len(answer.UnrankedFares), answer.UnrankedOmitted)
	}
}

// A search of one named provider counts the implausible fares it left out of the
// list shown apart, as a search of several does.
func TestMIK11533_SingleProviderCountsImplausibleFaresShownApart(t *testing.T) {
	saved, savedConv := soloSearch, flightCurrencyConverter
	t.Cleanup(func() { soloSearch, flightCurrencyConverter = saved, savedConv })
	flightCurrencyConverter = func(_ context.Context, amount float64, from, _ string) (float64, string) {
		return amount, from // no rate for anything
	}
	soloSearch = func(_ context.Context, provider, _, _, _ string, _ SearchOptions) (*models.FlightSearchResult, error) {
		wrongWay := nonstopAMSBCN(provider, 80, "07:00", "09:20")
		wrongWay.Currency = "XYZ" // no rate to EUR, so it is listed apart
		wrongWay.Legs[0].DepartureAirport, wrongWay.Legs[0].ArrivalAirport = wrongWay.Legs[0].ArrivalAirport, wrongWay.Legs[0].DepartureAirport
		return &models.FlightSearchResult{Success: true, Count: 1, Flights: []models.FlightResult{wrongWay}}, nil
	}
	answer, err := SearchProviders(t.Context(), []string{"easyjet"}, "AMS", "BCN", "2027-04-02", SearchOptions{Currency: "EUR"})
	if err != nil {
		t.Fatal(err)
	}
	if len(answer.UnrankedFares) != 0 || totalDrops(answer.ImplausibleDropped) != 1 {
		t.Errorf("unranked = %d, implausible dropped = %v, want the wrong-way fare counted, not listed", len(answer.UnrankedFares), answer.ImplausibleDropped)
	}
}

// The native round trip keeps only Skiplagged's round-trip fares; the one-way
// rows it leaves out are counted on its status, not lost from the count.
func TestMIK11533_NativeRoundTripCountsTheOneWayRowsItLeavesOut(t *testing.T) {
	saved := nativeSkiplagged
	t.Cleanup(func() { nativeSkiplagged = saved })
	nativeSkiplagged = func(context.Context, string, string, string, SearchOptions) (*models.FlightSearchResult, error) {
		return &models.FlightSearchResult{Success: true, Flights: []models.FlightResult{
			{Price: 200, Currency: "EUR", FareType: models.FareRoundTrip},
			{Price: 90, Currency: "EUR"},
			{Price: 95, Currency: "EUR"},
		}}, nil
	}
	native, statuses := searchNativeRoundTrip(context.Background(), batchexec.SharedClient(), "AMS", "PRG", "2026-10-17", "2026-10-24", SearchOptions{}, "EUR")
	if len(native) != 1 || native[0].Price != 200 || len(statuses) != 1 || statuses[0].Results != 1 || !strings.Contains(statuses[0].FixHint, "2 one-way") {
		t.Errorf("native = %+v, statuses = %+v, want the 200 EUR round trip and the 2 one-way rows named", native, statuses)
	}
	nativeSkiplagged = func(context.Context, string, string, string, SearchOptions) (*models.FlightSearchResult, error) {
		return &models.FlightSearchResult{Success: true, Flights: []models.FlightResult{{Price: 90, Currency: "EUR"}}}, nil
	}
	_, statuses = searchNativeRoundTrip(context.Background(), batchexec.SharedClient(), "AMS", "PRG", "2026-10-17", "2026-10-24", SearchOptions{}, "EUR")
	if len(statuses) != 1 || !strings.Contains(statuses[0].FixHint, "composed pairs used instead") || !strings.Contains(statuses[0].FixHint, "1 one-way") {
		t.Errorf("statuses = %+v, want no native fare and the 1 one-way row both said", statuses)
	}
}
