package hotels

import (
	"testing"

	"github.com/MikkoParkkola/trvl/internal/serpapi"
)

// oneRoomHotel wraps a set of rates under a single room of one seller, with the
// room's representative total at 500 and no representative nightly figure.
func oneRoomHotel(rates ...serpapi.PriceOption) *serpapi.Hotel {
	return roomWithRates(500, 0, rates...)
}

func serpRate(benefits string) serpapi.PriceOption {
	return serpapi.PriceOption{
		Source: "Booking.com", Link: "https://booking.com/x",
		TotalRate: serpapi.Rate{Extracted: 500}, RatePerNight: serpapi.Rate{Extracted: 100},
		Benefits: benefits,
	}
}

// A breakfast rate and a room-only rate at the same price survive as two rooms,
// each keeping its own board, rather than folding into one.
func TestSerpAPIDistinctBoardRatesSurvive(t *testing.T) {
	rooms := roomTypesFromSerpAPIHotel(oneRoomHotel(serpRate("Breakfast included"), serpRate("Room only")), "EUR", 1)
	if len(rooms) != 2 {
		t.Fatalf("distinct board rate plans collapsed into %d room(s); want 2", len(rooms))
	}
	var sawBreakfast, sawRoomOnly bool
	for _, r := range rooms {
		switch {
		case r.BreakfastIncluded != nil && *r.BreakfastIncluded && r.Board == "breakfast included":
			sawBreakfast = true
		case r.BreakfastIncluded == nil && r.Board == "":
			sawRoomOnly = true
		default:
			t.Errorf("unexpected board terms: breakfast=%v board=%q", r.BreakfastIncluded, r.Board)
		}
	}
	if !sawBreakfast || !sawRoomOnly {
		t.Errorf("want one breakfast room and one room-only room; got breakfast=%v roomOnly=%v", sawBreakfast, sawRoomOnly)
	}
}

// TERMS.3: two rates at the same displayed price that differ only in tax
// treatment -- one adds fees at checkout, one includes them -- stay two rates.
func TestSerpAPIRatesDifferingOnlyInTaxStayTwo(t *testing.T) {
	checkout := serpRate("")
	checkout.TotalRate.BeforeFeesExtracted = 500 // equal to total: fees added at checkout
	inclusive := serpRate("")
	inclusive.TotalRate.BeforeFeesExtracted = 450 // below total: fees baked in
	rooms := roomTypesFromSerpAPIHotel(oneRoomHotel(checkout, inclusive), "EUR", 1)
	if len(rooms) != 2 {
		t.Fatalf("rates differing only in tax collapsed into %d room(s); want 2", len(rooms))
	}
	var sawIncluded, sawCheckout bool
	for _, r := range rooms {
		if r.TaxesFeesIncluded == nil {
			t.Errorf("tax treatment left unknown: %+v", r)
			continue
		}
		if *r.TaxesFeesIncluded {
			sawIncluded = true
			if r.TaxesAndFees != 50 {
				t.Errorf("inclusive rate taxes = %v, want 50", r.TaxesAndFees)
			}
		} else {
			sawCheckout = true
		}
	}
	if !sawIncluded || !sawCheckout {
		t.Errorf("want one tax-included and one tax-at-checkout rate; got included=%v checkout=%v", sawIncluded, sawCheckout)
	}
}

// Rates differing only in cancellation terms stay two rates.
func TestSerpAPIDistinctCancellationRatesSurvive(t *testing.T) {
	refundable := serpRate("")
	refundable.FreeCancellation = true
	nonref := serpRate("")
	rooms := roomTypesFromSerpAPIHotel(oneRoomHotel(refundable, nonref), "EUR", 1)
	if len(rooms) != 2 {
		t.Fatalf("rates differing in cancellation collapsed into %d room(s); want 2", len(rooms))
	}
}

// A genuine duplicate -- the same rate listed twice -- still folds into one.
func TestSerpAPIIdenticalRatesStillFold(t *testing.T) {
	r := serpRate("Breakfast included")
	r.FreeCancellation = true
	if rooms := roomTypesFromSerpAPIHotel(oneRoomHotel(r, r), "EUR", 1); len(rooms) != 1 {
		t.Errorf("identical repeated rate kept as %d rooms; want 1", len(rooms))
	}
}

// The same rate written with different casing or spacing is still one card.
func TestSerpAPIBenefitsCasingFolds(t *testing.T) {
	if rooms := roomTypesFromSerpAPIHotel(oneRoomHotel(serpRate("Breakfast Included"), serpRate("breakfast  included")), "EUR", 1); len(rooms) != 1 {
		t.Errorf("one plan written two ways kept as %d rooms; want 1", len(rooms))
	}
}

// roomWithRates wraps a set of rates under a single room of one seller, with
// the room carrying its own representative total and nightly figures.
func roomWithRates(roomTotal, roomNightly float64, rates ...serpapi.PriceOption) *serpapi.Hotel {
	return &serpapi.Hotel{Prices: []serpapi.PriceOption{{
		Source:    "Booking.com",
		TotalRate: serpapi.Rate{Extracted: roomTotal},
		Rooms: []serpapi.RoomOption{{
			Name:         "Deluxe King",
			TotalRate:    serpapi.Rate{Extracted: roomTotal},
			RatePerNight: serpapi.Rate{Extracted: roomNightly},
			Rates:        rates,
		}},
	}}}
}

// Two rates under one room sit at different prices; the room carries only a
// single representative total and nightly figure. Each rate card must keep its
// own total and nightly, not be overwritten by the room's representatives.
func TestSerpAPINestedRateKeepsOwnPrice(t *testing.T) {
	cheap := serpRate("Room only")
	cheap.TotalRate = serpapi.Rate{Extracted: 400}
	cheap.RatePerNight = serpapi.Rate{Extracted: 80}
	dear := serpRate("Breakfast included")
	dear.TotalRate = serpapi.Rate{Extracted: 600}
	dear.RatePerNight = serpapi.Rate{Extracted: 120}
	rooms := roomTypesFromSerpAPIHotel(roomWithRates(500, 250, cheap, dear), "EUR", 1)
	if len(rooms) != 2 {
		t.Fatalf("got %d room(s); want 2", len(rooms))
	}
	byTotal := map[float64]RoomType{}
	for _, r := range rooms {
		byTotal[r.TotalPrice] = r
		if r.TotalPrice != r.Price {
			t.Errorf("Price %.0f and TotalPrice %.0f disagree", r.Price, r.TotalPrice)
		}
	}
	for total, wantNightly := range map[float64]float64{400: 80, 600: 120} {
		r, ok := byTotal[total]
		if !ok {
			t.Errorf("rate card with total %.0f missing; got totals %v", total, keys(byTotal))
			continue
		}
		if r.NightlyPrice != wantNightly {
			t.Errorf("total %.0f: nightly %.0f, want %.0f (room representative 250 leaked)", total, r.NightlyPrice, wantNightly)
		}
	}
}

func keys(m map[float64]RoomType) []float64 {
	out := make([]float64, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}

// A nested rate with no price of its own still falls back to the room's
// representative total, rather than vanishing.
func TestSerpAPIPricelessRateFallsBackToRoom(t *testing.T) {
	priceless := serpRate("Breakfast included")
	priceless.TotalRate = serpapi.Rate{}
	priceless.RatePerNight = serpapi.Rate{}
	rooms := roomTypesFromSerpAPIHotel(roomWithRates(500, 250, priceless), "EUR", 1)
	if len(rooms) != 1 {
		t.Fatalf("got %d room(s); want 1", len(rooms))
	}
	if rooms[0].TotalPrice != 500 {
		t.Errorf("price-less rate did not fall back to room total: got %.0f, want 500", rooms[0].TotalPrice)
	}
	if rooms[0].NightlyPrice != 250 {
		t.Errorf("price-less rate did not fall back to room nightly: got %.0f, want 250", rooms[0].NightlyPrice)
	}
	if rooms[0].BreakfastIncluded == nil || !*rooms[0].BreakfastIncluded {
		t.Errorf("price-less rate lost its board terms on fallback: breakfast=%v", rooms[0].BreakfastIncluded)
	}
}

// A nested rate that states only a per-night price keeps its own nightly but
// still takes the room's stay total, so it is not priced at the bare nightly.
func TestSerpAPINightlyOnlyRateKeepsRoomTotal(t *testing.T) {
	nightlyOnly := serpRate("Room only")
	nightlyOnly.TotalRate = serpapi.Rate{}
	nightlyOnly.RatePerNight = serpapi.Rate{Extracted: 80}
	rooms := roomTypesFromSerpAPIHotel(roomWithRates(500, 250, nightlyOnly), "EUR", 1)
	if len(rooms) != 1 {
		t.Fatalf("got %d room(s); want 1", len(rooms))
	}
	if rooms[0].TotalPrice != 500 {
		t.Errorf("nightly-only rate lost the room stay total: got %.0f, want 500", rooms[0].TotalPrice)
	}
	if rooms[0].NightlyPrice != 80 {
		t.Errorf("nightly-only rate lost its own nightly: got %.0f, want 80", rooms[0].NightlyPrice)
	}
}

// A provider offer with a plain room and no nested rates keeps taking the
// room's more specific total, not the provider's representative figure.
func TestSerpAPIProviderRoomPriceWins(t *testing.T) {
	hotel := &serpapi.Hotel{Prices: []serpapi.PriceOption{{
		Source:    "Booking.com",
		Link:      "https://booking.com/x",
		TotalRate: serpapi.Rate{Extracted: 500}, // provider representative
		Rooms: []serpapi.RoomOption{{
			Name:      "Deluxe King",
			TotalRate: serpapi.Rate{Extracted: 300}, // this room, more specific
		}},
	}}}
	rooms := roomTypesFromSerpAPIHotel(hotel, "EUR", 1)
	if len(rooms) != 1 {
		t.Fatalf("got %d room(s); want 1", len(rooms))
	}
	if rooms[0].TotalPrice != 300 {
		t.Errorf("provider total overrode the room's own: got %.0f, want 300", rooms[0].TotalPrice)
	}
}
