package models

import (
	"reflect"
	"testing"
)

// A folded itinerary shows one fare: its price, link and terms come from the
// same source, also when one provider returned the same flights twice.
func TestMIK11533_FoldedFareKeepsThePickedFaresTerms(t *testing.T) {
	legs := []FlightLeg{{AirlineCode: "FR", FlightNumber: "1234", DepartureTime: "2027-03-01T07:10"}}
	oneBag := 1
	carryOn := true
	plain := FlightResult{Provider: "kiwi", Price: 100, Currency: "EUR", BookingURL: "https://example.test/plain",
		FareType: "plain", CheckedBagsIncluded: &oneBag, CarryOnIncluded: &carryOn, Confidence: &Confidence{Rated: true, Score: 0.9},
		ComparablePrice: 130, ComparableBreakdown: "fare 100 + bag 30", Legs: legs}
	selfConnect := FlightResult{Provider: "kiwi", Price: 120, Currency: "EUR", BookingURL: "https://example.test/self",
		FareType: "virtual_interlining", SelfConnect: true, Warnings: []string{"self-connect: collect bags"}, Confidence: &Confidence{Rated: true, Score: 0.2},
		ComparablePrice: 145, ComparableBreakdown: "fare 120 + bag 25", Legs: legs}
	inherited := plain
	inherited.Sources = []PriceSource{{Provider: "earlier", Price: 50, Currency: "EUR", BookingURL: "https://example.test/earlier"}}

	cases := []struct {
		name string
		in   []FlightResult
		want FlightResult
	}{
		{"dearer self-connect fare second", []FlightResult{plain, selfConnect}, plain},
		{"cheaper self-connect fare second", []FlightResult{withPrice(plain, 140), withPrice(selfConnect, 90)}, withPrice(selfConnect, 90)},
		{"cheaper self-connect fare first", []FlightResult{withPrice(selfConnect, 90), withPrice(plain, 140)}, withPrice(selfConnect, 90)},
		{"unpriced self-connect fare first", []FlightResult{withPrice(selfConnect, 0), plain}, plain},
		// EUR 100 leads while the currencies tie; the second USD fare makes USD
		// the currency compared, and the USD 90 fare folded first wins again.
		{"earlier fare picked again when the compared currency changes",
			[]FlightResult{withCurrency(withPrice(selfConnect, 90), "USD"), plain, withCurrency(withPrice(plain, 120), "USD")},
			withCurrency(withPrice(selfConnect, 90), "USD")},
		// A source the first copy already listed has no row of its own, so it
		// is kept in Sources but cannot be the fare shown.
		{"source carried by the first copy is not picked", []FlightResult{inherited, selfConnect}, plain},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := ResolveFlightSources(tc.in)
			if len(got) != 1 {
				t.Fatalf("got %d rows, want the fares folded into 1", len(got))
			}
			g, w := got[0], tc.want
			if g.Price != w.Price || g.Currency != w.Currency || g.BookingURL != w.BookingURL {
				t.Fatalf("price %v %s link %s, want %v %s %s", g.Price, g.Currency, g.BookingURL, w.Price, w.Currency, w.BookingURL)
			}
			type terms struct {
				FareType    FareType
				SelfConnect bool
				Warnings    []string
				CarryOn     *bool
				Bags        *int
				Confidence  *Confidence
				Comparable  float64
				Breakdown   string
			}
			gt := terms{g.FareType, g.SelfConnect, g.Warnings, g.CarryOnIncluded, g.CheckedBagsIncluded, g.Confidence, g.ComparablePrice, g.ComparableBreakdown}
			wt := terms{w.FareType, w.SelfConnect, w.Warnings, w.CarryOnIncluded, w.CheckedBagsIncluded, w.Confidence, w.ComparablePrice, w.ComparableBreakdown}
			if !reflect.DeepEqual(gt, wt) {
				t.Errorf("terms %+v, want those of the fare shown: %+v", gt, wt)
			}
		})
	}
}

func withPrice(f FlightResult, p float64) FlightResult {
	f.Price = p
	return f
}

func withCurrency(f FlightResult, c string) FlightResult {
	f.Currency = c
	return f
}
