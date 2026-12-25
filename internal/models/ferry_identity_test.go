package models

import "testing"

// One sailing told by the ferry line and by a booking site is one row with
// both prices, although they name the port and the line differently
// (MIK-11598).
func TestFerrySailingFromTwoSourcesIsOneRow(t *testing.T) {
	sail := func(provider, city, station, dep, arr string, price float64, live PriceProvenance) GroundRoute {
		return GroundRoute{Provider: provider, Type: "ferry", Price: price, ComparablePrice: price, Currency: "EUR", PriceProvenance: live,
			Departure: GroundStop{City: city, Station: station, Time: dep},
			Arrival:   GroundStop{City: "Tallinn", Station: "D-Terminal", Time: arr}}
	}
	const seven, nine = "2027-02-10T07:30:00", "2027-02-10T09:30:00"
	got := ResolveGroundSources([]GroundRoute{
		sail("tallink", "Helsinki", "Helsinki West Terminal (MYSTAR)", seven, nine, 29.9, PriceLive),
		sail("tallink silja line", "HELSINKI", "HELSINKI", seven+"+02:00", nine+"+02:00", 38.9, PriceLive),
		sail("viking line", "HELSINKI", "HELSINKI", seven, nine, 24, PriceLive),
		sail("vikingline", "Helsinki", "Katajanokka", seven, nine, 22, PriceEstimated),
		sail("tallink", "Helsinki", "Helsinki West Terminal (MYSTAR)", "2027-02-10T10:30:00", "2027-02-10T12:30:00", 34.9, PriceLive),
	})
	if len(got) != 3 {
		t.Fatalf("%d rows, want 3: Tallink 07:30, Viking 07:30, Tallink 10:30: %+v", len(got), got)
	}
	if got[0].Price != 29.9 || got[0].Provider != "tallink" || len(got[0].Sources) != 2 {
		t.Errorf("Tallink 07:30 = %v from %s with %d sources, want 29.9 from tallink with 2", got[0].Price, got[0].Provider, len(got[0].Sources))
	}
	if got[1].Price != 24 || got[1].PriceProvenance != PriceLive || len(got[1].Sources) != 2 {
		t.Errorf("Viking 07:30 = %v (%s) with %d sources, want the live 24 with 2", got[1].Price, got[1].PriceProvenance, len(got[1].Sources))
	}
}

// Two connections with the same ends, and two rows that name no line, may be
// different boats: each keeps its own row and link.
func TestUnclearFerryRowsAreNotMerged(t *testing.T) {
	row := func(provider, link string, transfers int) GroundRoute {
		return GroundRoute{Provider: provider, Type: "ferry", Price: 40, Currency: "EUR", Transfers: transfers, BookingURL: link,
			Departure: GroundStop{City: "Piraeus", Time: "2027-07-01T07:00:00"}, Arrival: GroundStop{City: "Milos", Time: "2027-07-01T15:00:00"}}
	}
	got := ResolveGroundSources([]GroundRoute{
		row("seajets", "https://a", 1), row("seajets", "https://b", 1),
		row("ferryhopper", "https://c", 0), row("ferryhopper", "https://d", 0),
	})
	if len(got) != 4 {
		t.Errorf("%d rows, want all 4 kept", len(got))
	}
}
