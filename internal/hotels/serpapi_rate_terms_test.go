package hotels

import (
	"encoding/json"
	"strconv"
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
		case r.BreakfastIncluded != nil && *r.BreakfastIncluded && r.Board == "breakfast_included":
			sawBreakfast = true
		case r.BreakfastIncluded != nil && !*r.BreakfastIncluded && r.Board == "room_only":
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

// Breakfast is promised only when the rate says so: its own flag first, then its
// inclusions, then plain words in its benefits; anything else stays unknown.
func TestSerpAPIBreakfastIsOnlyWhatTheRateSays(t *testing.T) {
	yes, no := true, false
	for _, tc := range []struct {
		name, benefits string
		inclusions     []string
		flag, want     *bool
		board          string
	}{
		{"flag yes, no text", "", nil, &yes, &yes, "breakfast_included"},
		{"flag no beats the text", "Breakfast included", nil, &no, &no, ""},
		{"flag no keeps quiet about dinner", "Dinner included", nil, &no, &no, ""},
		{"flag no beats the inclusions", "", []string{"breakfast"}, &no, &no, ""},
		{"flag yes beats the text", "Room only", nil, &yes, &yes, "breakfast_included"},
		{"flag yes keeps half board", "Half board", nil, &yes, &yes, "half_board"},
		{"in the inclusions", "", []string{"1 king bed", "Breakfast"}, nil, &yes, "breakfast_included"},
		{"text included", "Free WiFi, breakfast included", nil, nil, &yes, "breakfast_included"},
		{"text free", "Free breakfast", nil, nil, &yes, "breakfast_included"},
		{"text complimentary", "Complimentary breakfast", nil, nil, &yes, "breakfast_included"},
		{"text includes", "Includes breakfast for two", nil, nil, &yes, "breakfast_included"},
		{"text no free", "No free breakfast", nil, nil, &no, "room_only"},
		{"one word", "Breakfast", nil, nil, &yes, "breakfast_included"},
		{"text none", "No breakfast", nil, nil, &no, "room_only"},
		{"text not included", "Breakfast not included", nil, nil, &no, "room_only"},
		{"extra charge", "Breakfast, available for a fee", nil, nil, nil, ""},
		{"silent", "Earn points", []string{"Suite"}, nil, nil, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rate := serpRate(tc.benefits)
			rate.Inclusions, rate.BreakfastIncluded = tc.inclusions, tc.flag
			rooms := roomTypesFromSerpAPIHotel(oneRoomHotel(rate), "EUR", 1)
			if len(rooms) != 1 {
				t.Fatalf("got %d rooms, want 1", len(rooms))
			}
			if got := rooms[0]; boolText(got.BreakfastIncluded) != boolText(tc.want) || got.Board != tc.board {
				t.Errorf("breakfast %s, board %q; want %s, %q", boolText(got.BreakfastIncluded), got.Board, boolText(tc.want), tc.board)
			}
		})
	}
}

// What a seller says about its own lead offer is not a promise about each rate.
func TestSerpAPISellerBreakfastIsNotCopiedToRates(t *testing.T) {
	hotel := oneRoomHotel(serpRate(""))
	hotel.Prices[0].Benefits = "Breakfast included"
	rooms := roomTypesFromSerpAPIHotel(hotel, "EUR", 1)
	if len(rooms) != 1 || rooms[0].BreakfastIncluded != nil || rooms[0].Board != "" || rooms[0].RatePlanName != "" {
		t.Fatalf("the rate borrowed the seller's breakfast: %+v", rooms)
	}
}

func boolText(b *bool) string {
	if b == nil {
		return "unknown"
	}
	return strconv.FormatBool(*b)
}

// The flag is read from a reply in SerpAPI's documented shape.
func TestSerpAPIBreakfastFlagIsDecoded(t *testing.T) {
	var hotel serpapi.Hotel
	reply := `{"name":"Hotel X","prices":[{"source":"Booking.com","rooms":[{"name":"King","rates":[
		{"total_rate":{"extracted_lowest":300},"num_guests":2,"breakfast_included":true,"inclusions":["1 king bed","breakfast"]},
		{"total_rate":{"extracted_lowest":280},"num_guests":2}]}]}]}`
	if err := json.Unmarshal([]byte(reply), &hotel); err != nil {
		t.Fatal(err)
	}
	rooms := roomTypesFromSerpAPIHotel(&hotel, "EUR", 1)
	if len(rooms) != 2 || boolText(rooms[0].BreakfastIncluded) != "unknown" || boolText(rooms[1].BreakfastIncluded) != "true" {
		t.Fatalf("want 280 with breakfast unknown and 300 with breakfast, got %+v", rooms)
	}
}

// A seller can say "no breakfast" in many ways; none may read as a promise.
func TestBoardTextNegatedBreakfast(t *testing.T) {
	for text, want := range map[string]string{
		"No complimentary breakfast":                  "false",
		"Without complimentary breakfast":             "false",
		"This rate never includes breakfast":          "false",
		"This rate does not include breakfast":        "false",
		"No free breakfast":                           "false",
		"Breakfast is not included":                   "false",
		"Breakfast not included":                      "false",
		"Complimentary breakfast":                     "true",
		"Rate includes breakfast":                     "true",
		"No prepayment needed, breakfast included":    "true",
		"Lunch not included, breakfast included":      "true",
		"Without prepayment, complimentary breakfast": "true",
	} {
		if _, got := extractBoardMetadata(text); boolText(got) != want {
			t.Errorf("%q: breakfast %s, want %s", text, boolText(got), want)
		}
	}
}
