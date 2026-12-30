package flights

import (
	"context"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/baggage"
	"github.com/MikkoParkkola/trvl/internal/batchexec"
	"github.com/MikkoParkkola/trvl/internal/models"
)

// leg is a one-leg AMS-BCN itinerary departing and arriving at the given times.
func nonstopAMSBCN(provider string, price float64, dep, arr string) models.FlightResult {
	return models.FlightResult{
		Price: price, Currency: "EUR", Provider: provider, Duration: 140,
		Legs: []models.FlightLeg{{
			DepartureAirport: models.AirportInfo{Code: "AMS"}, ArrivalAirport: models.AirportInfo{Code: "BCN"},
			DepartureTime: "2027-04-08T" + dep, ArrivalTime: "2027-04-08T" + arr, AirlineCode: "KL", FlightNumber: "1",
		}},
	}
}

// The breakdown next to a converted all-in cost names its amounts in the fare's
// currency, not in euro.
func TestMIK11533_BaggageBreakdownIsInTheFareCurrency(t *testing.T) {
	saved := flightCurrencyConverter
	t.Cleanup(func() { flightCurrencyConverter = saved })
	flightCurrencyConverter = func(_ context.Context, amount float64, from, to string) (float64, string) {
		if from == "EUR" && to == "USD" {
			return amount * 2, to // 1 EUR = 2 USD
		}
		return amount, from
	}
	allIn, breakdown, ok := AllInCostIn(t.Context(), 100, "USD", "FR", baggage.FareBags{}, false, true, nil, 1)
	if !ok || allIn != 130 || breakdown != "+USD 30 carry-on" {
		t.Errorf("all-in = %.0f, breakdown = %q, ok = %v, want 130 and \"+USD 30 carry-on\"", allIn, breakdown, ok)
	}
	if _, breakdown, _ := AllInCostIn(t.Context(), 100, "EUR", "FR", baggage.FareBags{}, false, true, nil, 1); breakdown != "+€15 carry-on" {
		t.Errorf("a fare in EUR: breakdown = %q, want the euro text unchanged", breakdown)
	}
}

// A converted amount in the breakdown is written to the currency's smallest
// unit: cents where a currency has them, thousandths where it has three, no
// decimals where it has none. This is display rounding; the all-in cost keeps
// the unrounded sum.
func TestMIK11533_BaggageBreakdownKeepsTheMinorUnits(t *testing.T) {
	saved := flightCurrencyConverter
	t.Cleanup(func() { flightCurrencyConverter = saved })
	rates := map[string]float64{"USD": 1.1, "JPY": 161, "KWD": 0.333}
	flightCurrencyConverter = func(_ context.Context, amount float64, _, to string) (float64, string) {
		return amount * rates[to], to
	}
	allIn, breakdown, ok := AllInCostIn(t.Context(), 100, "USD", "FR", baggage.FareBags{}, false, true, nil, 1)
	if !ok || breakdown != "+USD 16.5 carry-on" || allIn < 116.49 || allIn > 116.51 {
		t.Errorf("USD: all-in = %.2f, breakdown = %q, ok = %v, want 116.50 and \"+USD 16.5 carry-on\"", allIn, breakdown, ok)
	}
	if _, breakdown, _ := AllInCostIn(t.Context(), 10000, "JPY", "FR", baggage.FareBags{}, false, true, nil, 1); breakdown != "+JPY 2415 carry-on" {
		t.Errorf("JPY: breakdown = %q, want \"+JPY 2415 carry-on\"", breakdown)
	}
	if _, breakdown, _ := AllInCostIn(t.Context(), 100, "KWD", "FR", baggage.FareBags{}, false, true, nil, 1); breakdown != "+KWD 4.995 carry-on" {
		t.Errorf("KWD: breakdown = %q, want \"+KWD 4.995 carry-on\"", breakdown)
	}
}

// The default search's note: a limit under the page's one fare says so, and a
// limit that another filter also fails says nothing.
func TestMIK11533_DefaultSearchBudgetNote(t *testing.T) {
	ts := flightsTestServer(t, 200, makeFlightResponseBody(t)) // one HEL-NRT fare, 350 EUR, Finnair
	defer ts.Close()
	client := batchexec.NewTestClient(ts.URL)

	result, err := SearchFlightsWithClient(WithGoogleGrant(t.Context()), client, "HEL", "NRT", "2026-06-15", SearchOptions{MaxPrice: 100})
	if err != nil {
		t.Fatal(err)
	}
	if result.BudgetNote != "1 fare above the 100 EUR limit; the cheapest is 350 EUR" {
		t.Errorf("note = %q, want the 350 EUR fare named", result.BudgetNote)
	}
	other, err := SearchFlightsWithClient(WithGoogleGrant(t.Context()), client, "HEL", "NRT", "2026-06-15", SearchOptions{MaxPrice: 100, Airlines: []string{"LH"}})
	if err != nil {
		t.Fatal(err)
	}
	if other.BudgetNote != "" {
		t.Errorf("note = %q, want none: the airline filter would drop the fare at any price", other.BudgetNote)
	}
}

// The budget note counts the fares the search would have shown: one flying the
// wrong way is not one, and the same itinerary from two sources is one fare.
func TestMIK11533_BudgetNoteCountsPlausibleDistinctFares(t *testing.T) {
	wrongWay := nonstopAMSBCN("kiwi", 90, "07:00", "09:20")
	wrongWay.Legs[0].DepartureAirport, wrongWay.Legs[0].ArrivalAirport = wrongWay.Legs[0].ArrivalAirport, wrongWay.Legs[0].DepartureAirport
	rows := []models.FlightResult{
		wrongWay, // BCN to AMS on an AMS to BCN search
		nonstopAMSBCN("kiwi", 120, "07:00", "09:20"),   // the same itinerary ...
		nonstopAMSBCN("google", 125, "07:00", "09:20"), // ... from a second source
		nonstopAMSBCN("kiwi", 130, "12:00", "14:20"),
	}
	eligible := plausibleDistinct(rows, "AMS", "BCN", "")
	got := budgetNote(SearchOptions{MaxPrice: 105}, "EUR", eligible, 0)
	if got != "2 fares above the 105 EUR limit; the cheapest is 120 EUR" {
		t.Errorf("note = %q, want 2 fares (the duplicate counted once, the implausible one not at all), cheapest 120", got)
	}
}
