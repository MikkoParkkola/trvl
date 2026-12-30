package hotels

import (
	"testing"

	"github.com/MikkoParkkola/trvl/internal/models"
	"github.com/MikkoParkkola/trvl/internal/serpapi"
)

func plainRoomHotel(offer, room serpapi.Rate) *serpapi.Hotel {
	return &serpapi.Hotel{Prices: []serpapi.PriceOption{{
		Source: "Booking.com", TotalRate: offer,
		Rooms: []serpapi.RoomOption{{Name: "Deluxe King", TotalRate: room}},
	}}}
}

// The fee and the tax flag describe the total that is shown. When the room
// states its own total, the seller's representative figures say nothing about it.
func TestSerpAPITaxesComeFromTheShownTotal(t *testing.T) {
	yes, no := true, false
	for _, tc := range []struct {
		name        string
		offer, room serpapi.Rate
		total, fees float64
		included    *bool
	}{
		{"room states no before-fees figure",
			serpapi.Rate{Extracted: 500, BeforeFeesExtracted: 440}, serpapi.Rate{Extracted: 300}, 300, 0, nil},
		{"room states its own fees",
			serpapi.Rate{Extracted: 500, BeforeFeesExtracted: 440}, serpapi.Rate{Extracted: 300, BeforeFeesExtracted: 270}, 300, 30, &yes},
		{"room adds fees at checkout, seller does not",
			serpapi.Rate{Extracted: 500, BeforeFeesExtracted: 440}, serpapi.Rate{Extracted: 300, BeforeFeesExtracted: 300}, 300, 0, &no},
		{"room states no total",
			serpapi.Rate{Extracted: 500, BeforeFeesExtracted: 440}, serpapi.Rate{}, 500, 60, &yes},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rooms := roomTypesFromSerpAPIHotel(plainRoomHotel(tc.offer, tc.room), "EUR", 2)
			if len(rooms) != 1 {
				t.Fatalf("got %d rooms, want 1", len(rooms))
			}
			r := rooms[0]
			if r.TotalPrice != tc.total || r.TaxesAndFees != tc.fees {
				t.Errorf("total %v with fees %v, want %v with %v", r.TotalPrice, r.TaxesAndFees, tc.total, tc.fees)
			}
			if (r.TaxesFeesIncluded == nil) != (tc.included == nil) ||
				(tc.included != nil && *r.TaxesFeesIncluded != *tc.included) {
				t.Errorf("taxes included flag is wrong: got %v, want %v", r.TaxesFeesIncluded, tc.included)
			}
		})
	}
}

// 120 a night for five nights is 600, dearer than a stated 400 for the stay.
func TestSerpAPINightlyOnlyRateIsPricedForTheStay(t *testing.T) {
	night, stay := serpRate("Room only"), serpRate("Breakfast included")
	night.TotalRate, night.RatePerNight = serpapi.Rate{}, serpapi.Rate{Extracted: 120}
	stay.TotalRate, stay.RatePerNight = serpapi.Rate{Extracted: 400}, serpapi.Rate{Extracted: 80}
	hotel := &serpapi.Hotel{Prices: []serpapi.PriceOption{{
		Source: "Booking.com",
		Rooms:  []serpapi.RoomOption{{Name: "Deluxe King", Rates: []serpapi.PriceOption{night, stay}}},
	}}}
	rooms := roomTypesFromSerpAPIHotel(hotel, "EUR", 5)
	if len(rooms) != 2 {
		t.Fatalf("got %d rooms, want 2", len(rooms))
	}
	if rooms[0].TotalPrice != 400 {
		t.Errorf("first room costs %v for the stay, want the 400 one", rooms[0].TotalPrice)
	}
	if r := rooms[1]; r.Price != 600 || r.TotalPrice != 600 || r.NightlyPrice != 120 || r.TaxesFeesIncluded != nil {
		t.Errorf("nightly-only room = price %v, total %v, nightly %v, taxes %v; want 600, 600, 120, unstated",
			r.Price, r.TotalPrice, r.NightlyPrice, r.TaxesFeesIncluded)
	}
}

func TestSerpAPINightlyOnlySellerIsPricedForTheStay(t *testing.T) {
	hotel := &serpapi.Hotel{Prices: []serpapi.PriceOption{
		{Source: "Nightly", RatePerNight: serpapi.Rate{Extracted: 120}},
		{Source: "Stay", TotalRate: serpapi.Rate{Extracted: 400}},
	}}
	sellers := providerPricesFromSerpAPIHotel(hotel, "EUR", 5)
	if len(sellers) != 2 || sellers[0].Provider != "Stay" {
		t.Fatalf("sellers = %+v, want Stay first of two", sellers)
	}
	if s := sellers[1]; s.Price != 600 || s.TotalPrice != 600 || s.NightlyPrice != 120 ||
		s.PriceBasis != models.PriceBasisRoomTotal || s.PriceConfidence != models.PriceConfidenceRoomLevel {
		t.Errorf("nightly-only seller = %+v, want 600 for the stay, 120 a night, basis room total, room level", s)
	}
}

// A total the seller states is not dropped for one worked out from its night.
func TestSerpAPIStatedTotalSurvivesAnEqualWorkedOutOne(t *testing.T) {
	sellers := providerPricesFromSerpAPIHotel(&serpapi.Hotel{Prices: []serpapi.PriceOption{
		{Source: "Booking.com", Link: "a", RatePerNight: serpapi.Rate{Extracted: 120}},
		{Source: "Booking.com", Link: "b", TotalRate: serpapi.Rate{Extracted: 600, BeforeFeesExtracted: 600}},
	}}, "EUR", 5)
	for _, s := range sellers {
		if s.TaxAddedAtCheckout {
			return
		}
	}
	t.Errorf("the stated 600 with fees at checkout is gone: %+v", sellers)
}

func TestSerpAPINightlyOnlyOfferWithoutRatesIsPricedForTheStay(t *testing.T) {
	night := serpapi.Rate{Extracted: 120}
	for name, offer := range map[string]serpapi.PriceOption{
		"no rooms":           {Source: "Booking.com", RatePerNight: night},
		"room without rates": {Source: "Booking.com", Rooms: []serpapi.RoomOption{{Name: "Deluxe King", RatePerNight: night}}},
	} {
		rooms := roomTypesFromSerpAPIHotel(&serpapi.Hotel{Prices: []serpapi.PriceOption{offer}}, "EUR", 5)
		if len(rooms) != 1 || rooms[0].Price != 600 || rooms[0].TotalPrice != 600 || rooms[0].NightlyPrice != 120 {
			t.Errorf("%s: %+v, want one room at 600 for the stay, 120 a night", name, rooms)
		}
	}
}

// The room's fees are for the room's total, not for a rate with its own.
func TestSerpAPINestedRateDoesNotTakeTheRoomFees(t *testing.T) {
	rate := serpRate("Room only")
	rate.TotalRate = serpapi.Rate{Extracted: 300}
	hotel := roomWithRates(500, 250, rate)
	hotel.Prices[0].Rooms[0].TotalRate.BeforeFeesExtracted = 440
	rooms := roomTypesFromSerpAPIHotel(hotel, "EUR", 2)
	if len(rooms) != 1 || rooms[0].TotalPrice != 300 || rooms[0].TaxesAndFees != 0 || rooms[0].TaxesFeesIncluded != nil {
		t.Errorf("rooms = %+v, want one at 300 with fees unstated", rooms)
	}
}
