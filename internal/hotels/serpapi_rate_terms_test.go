package hotels

import (
	"testing"

	"github.com/MikkoParkkola/trvl/internal/serpapi"
)

// oneRoomHotel wraps a set of rates under a single room of one seller.
func oneRoomHotel(rates ...serpapi.PriceOption) *serpapi.Hotel {
	return &serpapi.Hotel{Prices: []serpapi.PriceOption{{
		Source:    "Booking.com",
		TotalRate: serpapi.Rate{Extracted: 500},
		Rooms: []serpapi.RoomOption{{
			Name:      "Deluxe King",
			TotalRate: serpapi.Rate{Extracted: 500},
			Rates:     rates,
		}},
	}}}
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
	rooms := roomTypesFromSerpAPIHotel(oneRoomHotel(serpRate("Breakfast included"), serpRate("Room only")), "EUR")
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
	rooms := roomTypesFromSerpAPIHotel(oneRoomHotel(checkout, inclusive), "EUR")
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
	rooms := roomTypesFromSerpAPIHotel(oneRoomHotel(refundable, nonref), "EUR")
	if len(rooms) != 2 {
		t.Fatalf("rates differing in cancellation collapsed into %d room(s); want 2", len(rooms))
	}
}

// A genuine duplicate -- the same rate listed twice -- still folds into one.
func TestSerpAPIIdenticalRatesStillFold(t *testing.T) {
	r := serpRate("Breakfast included")
	r.FreeCancellation = true
	if rooms := roomTypesFromSerpAPIHotel(oneRoomHotel(r, r), "EUR"); len(rooms) != 1 {
		t.Errorf("identical repeated rate kept as %d rooms; want 1", len(rooms))
	}
}

// The same rate written with different casing or spacing is still one card.
func TestSerpAPIBenefitsCasingFolds(t *testing.T) {
	if rooms := roomTypesFromSerpAPIHotel(oneRoomHotel(serpRate("Breakfast Included"), serpRate("breakfast  included")), "EUR"); len(rooms) != 1 {
		t.Errorf("one plan written two ways kept as %d rooms; want 1", len(rooms))
	}
}
