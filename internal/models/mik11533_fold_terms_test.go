package models

import "testing"

// A folded itinerary shows one fare: its price, link and terms come from the
// same source, also when one provider returned the same flights twice.
func TestMIK11533_FoldedFareKeepsThePickedFaresTerms(t *testing.T) {
	legs := []FlightLeg{{AirlineCode: "FR", FlightNumber: "1234", DepartureTime: "2027-03-01T07:10"}}
	oneBag := 1
	plain := FlightResult{Provider: "kiwi", Price: 100, Currency: "EUR", BookingURL: "https://example.test/plain",
		FareType: "plain", CheckedBagsIncluded: &oneBag, Legs: legs}
	selfConnect := FlightResult{Provider: "kiwi", Price: 120, Currency: "EUR", BookingURL: "https://example.test/self",
		FareType: "virtual_interlining", SelfConnect: true, Warnings: []string{"self-connect: collect bags"}, Legs: legs}

	cases := []struct {
		name string
		in   []FlightResult
		want FlightResult
	}{
		{"dearer self-connect fare second", []FlightResult{plain, selfConnect}, plain},
		{"cheaper self-connect fare second", []FlightResult{withPrice(plain, 140), withPrice(selfConnect, 90)}, withPrice(selfConnect, 90)},
		{"cheaper self-connect fare first", []FlightResult{withPrice(selfConnect, 90), withPrice(plain, 140)}, withPrice(selfConnect, 90)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := ResolveFlightSources(tc.in)
			if len(got) != 1 {
				t.Fatalf("got %d rows, want the two fares folded into 1", len(got))
			}
			g, w := got[0], tc.want
			if g.Price != w.Price || g.BookingURL != w.BookingURL {
				t.Fatalf("price %v link %s, want %v %s", g.Price, g.BookingURL, w.Price, w.BookingURL)
			}
			if g.FareType != w.FareType || g.SelfConnect != w.SelfConnect || len(g.Warnings) != len(w.Warnings) || (g.CheckedBagsIncluded == nil) != (w.CheckedBagsIncluded == nil) {
				t.Errorf("terms fare_type=%q self_connect=%v warnings=%v bags=%v, want those of the %v fare: %q %v %v %v",
					g.FareType, g.SelfConnect, g.Warnings, g.CheckedBagsIncluded != nil, w.Price, w.FareType, w.SelfConnect, w.Warnings, w.CheckedBagsIncluded != nil)
			}
		})
	}
}

func withPrice(f FlightResult, p float64) FlightResult {
	f.Price = p
	return f
}
