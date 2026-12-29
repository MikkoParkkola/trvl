package hotels

import (
	"context"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/models"
	"github.com/MikkoParkkola/trvl/internal/serpapi"
)

func stayFor(total float64) serpapi.Rate { return serpapi.Rate{Extracted: total} }

// nestedRates runs one seller's offer through the room fallback. The offer and
// the room both state 500, the lowest of the rates inside.
func nestedRates(t *testing.T, rates ...serpapi.PriceOption) []RoomType {
	t.Helper()
	stubSerpAPIFallbackNoPlace(t, &serpapi.Response{Properties: []serpapi.Hotel{{
		Name: "Harbour Inn",
		Prices: []serpapi.PriceOption{{
			Source: "Quayside", Benefits: "Free breakfast", FreeCancellation: true, FreeCancellationUntilDate: "2027-03-01", TotalRate: stayFor(500),
			Rooms: []serpapi.RoomOption{{Name: "Harbour Double", TotalRate: stayFor(500), Rates: rates}},
		}},
	}}}, false)
	rooms, _, _ := trySerpAPIRoomFallback(context.Background(), RoomSearchOptions{
		HotelID: "Harbour Inn", Location: "Ischia", CheckIn: "2026-07-30", CheckOut: "2026-08-04", Currency: "EUR", Guests: 2,
	})
	return rooms
}

func TestSerpAPINestedRatesKeepTheirOwnPriceAndTerms(t *testing.T) {
	rooms := nestedRates(t,
		serpapi.PriceOption{TotalRate: stayFor(500)},
		serpapi.PriceOption{TotalRate: stayFor(620), Benefits: "Breakfast included", FreeCancellation: true})
	if len(rooms) != 2 {
		t.Fatalf("%d rates, want 2: %+v", len(rooms), rooms)
	}
	cheap, flexible := rooms[0], rooms[1]
	if cheap.TotalPrice != 500 || cheap.FreeCancellation != nil || cheap.BreakfastIncluded != nil {
		t.Errorf("the bare rate reads %+v; want 500 with cancellation and breakfast unknown", cheap)
	}
	if flexible.TotalPrice != 620 || flexible.FreeCancellation == nil || flexible.BreakfastIncluded == nil {
		t.Errorf("the flexible rate reads %+v; want 620 with both terms", flexible)
	}
	if cheap.Provider != "Quayside" || flexible.Provider != "Quayside" {
		t.Errorf("sellers = %q, %q", cheap.Provider, flexible.Provider)
	}
}

func TestSerpAPINestedRatesApartByMeals(t *testing.T) {
	if rooms := nestedRates(t, serpapi.PriceOption{TotalRate: stayFor(500), Benefits: "Room only"},
		serpapi.PriceOption{TotalRate: stayFor(500), Benefits: "Breakfast included"}); len(rooms) != 2 {
		t.Errorf("%d rates at one price, want both: %+v", len(rooms), rooms)
	}
}

func TestSerpAPISoleNestedRateSpeaksForTheOffer(t *testing.T) {
	rooms := nestedRates(t, serpapi.PriceOption{})
	if len(rooms) != 1 || rooms[0].TotalPrice != 500 || rooms[0].FreeCancellation == nil || rooms[0].BreakfastIncluded == nil {
		t.Errorf("rooms = %+v; want the offer's price and terms", rooms)
	}
}

// Quotes that look alike are two rates once both state a term and disagree. A
// silent one under the same ID is the same rate, and what the other knew is kept.
func TestInventoryOptionsApartByRefundTerms(t *testing.T) {
	for name, set := range map[string]func(*models.RoomInventoryQuote, bool){
		"refundable":        func(q *models.RoomInventoryQuote, v bool) { q.Refundable = &v },
		"free cancellation": func(q *models.RoomInventoryQuote, v bool) { q.FreeCancellation = &v },
		"taxes":             func(q *models.RoomInventoryQuote, v bool) { q.TaxesFeesIncluded = &v },
	} {
		silent := models.RoomInventoryQuote{Provider: "Quayside", RateID: "r1", ProviderRoomName: "Harbour Double", TotalPrice: 180, Currency: "EUR"}
		agrees, denies := silent, silent
		set(&agrees, true)
		set(&denies, false)
		if got := appendRoomInventoryOption([]models.RoomInventoryQuote{agrees}, denies); len(got) != 2 {
			t.Errorf("%s: %d options, want 2", name, len(got))
		}
		got := appendRoomInventoryOption([]models.RoomInventoryQuote{silent}, agrees)
		if len(got) != 1 || !sameRateTerms(got[0], agrees) || sameRateTerms(got[0], denies) {
			t.Errorf("%s: %+v, want one option that states it", name, got)
		}
	}
}

func TestSerpAPINightAndStayAtOneFigureAreTwoRates(t *testing.T) {
	night := serpapi.Rate{Extracted: 150}
	if rooms := nestedRates(t, serpapi.PriceOption{TotalRate: stayFor(150)}, serpapi.PriceOption{RatePerNight: night}); len(rooms) != 2 {
		t.Errorf("%d rates, want 150 for the stay and 150 a night: %+v", len(rooms), rooms)
	}
}

// Two rates under one ID with opposite refund terms: a sighting that names only
// the meal cannot tell which it is, so neither takes the breakfast.
func TestSharedRateIDWithOppositeTermsStaysUndecided(t *testing.T) {
	rate := func(refundable, breakfast *bool) models.RoomInventoryQuote {
		return models.RoomInventoryQuote{Provider: "Quayside", RateID: "r1", TotalPrice: 180, Currency: "EUR", Refundable: refundable, BreakfastIncluded: breakfast}
	}
	var got []models.RoomInventoryQuote
	for _, q := range []models.RoomInventoryQuote{rate(boolPtr(true), nil), rate(boolPtr(false), nil), rate(nil, boolPtr(true))} {
		got = appendRoomInventoryOption(got, q)
	}
	if len(got) != 3 {
		t.Errorf("%d options, want both rates and the vague sighting", len(got))
	}
	for _, q := range got {
		if q.Refundable != nil && q.BreakfastIncluded != nil {
			t.Errorf("refundable %v took a breakfast no seller stated with it", *q.Refundable)
		}
	}
}

// Two partial sightings make one full rate only when they share a rate ID.
func TestPartialSightingsJoinTermsOnlyUnderOneRateID(t *testing.T) {
	for _, id := range []string{"", "r1"} {
		base := models.RoomInventoryQuote{Provider: "Quayside", RateID: id, TotalPrice: 180, Currency: "EUR"}
		refund, cancel, tax := base, base, base
		refund.Refundable, cancel.FreeCancellation, tax.TaxesFeesIncluded = boolPtr(true), boolPtr(true), boolPtr(true)
		sightings := []models.RoomInventoryQuote{refund, cancel, tax}
		for first := range sightings {
			var got []models.RoomInventoryQuote
			for i := range sightings {
				got = appendRoomInventoryOption(got, sightings[(first+i)%3])
			}
			stated := 0
			for _, term := range []*bool{got[0].Refundable, got[0].FreeCancellation, got[0].TaxesFeesIncluded} {
				if term != nil {
					stated++
				}
			}
			want := 1
			if id != "" {
				want = 3
			}
			if stated != want {
				t.Errorf("rate ID %q, sighting %d first: %d terms stated, want %d", id, first, stated, want)
			}
		}
	}
}

func TestSerpAPISoleRateKeepsTheRoomsNightPrice(t *testing.T) {
	offer := serpapi.PriceOption{Source: "Quayside", Rooms: []serpapi.RoomOption{{
		Name: "Harbour Double", TotalRate: stayFor(500), RatePerNight: serpapi.Rate{Extracted: 100},
		Rates: []serpapi.PriceOption{{TotalRate: stayFor(500)}},
	}}}
	rooms := roomTypesFromSerpAPIHotel(&serpapi.Hotel{Prices: []serpapi.PriceOption{offer}}, "EUR")
	if len(rooms) != 1 || rooms[0].NightlyPrice != 100 || rooms[0].TotalPrice != 500 {
		t.Errorf("rooms = %+v; want 100 a night and 500 in total", rooms)
	}
}

// The room's price is all there is: it stays, tied to no rate's terms.
func TestSerpAPIRoomOfUnpricedRatesKeepsItsPrice(t *testing.T) {
	rooms := nestedRates(t, serpapi.PriceOption{Benefits: "Room only"}, serpapi.PriceOption{FreeCancellation: true})
	if len(rooms) != 1 || rooms[0].Name != "Harbour Double" || rooms[0].TotalPrice != 500 || rooms[0].FreeCancellation != nil {
		t.Errorf("rooms = %+v; want Harbour Double at 500 with terms unknown", rooms)
	}
}

func TestSerpAPIUnpricedRateTakesNoSiblingsPrice(t *testing.T) {
	rooms := nestedRates(t, serpapi.PriceOption{TotalRate: stayFor(500)}, serpapi.PriceOption{FreeCancellation: true})
	if len(rooms) != 1 || rooms[0].FreeCancellation != nil {
		t.Errorf("rooms = %+v; want only the rate that states a price", rooms)
	}
}
