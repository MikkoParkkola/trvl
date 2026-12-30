package hotels

import (
	"slices"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/models"
)

// joinRoom is a made-up priced room of one seller.
func joinRoom(source, name string, price float64) RoomType {
	return RoomType{
		Name: name, Price: price, NightlyPrice: price, Currency: "EUR",
		Provider: source, Source: source, MatchConfidence: models.RoomInventoryMatchExact,
	}
}

func sized(r RoomType, bed string, m2 float64) RoomType {
	r.BedType, r.SizeM2 = bed, m2
	return r
}

// quotePrices lists every price a merged list still shows, each quote once.
func quotePrices(rooms []RoomType) []float64 {
	var out []float64
	for _, r := range rooms {
		if len(r.InventoryOptions) == 0 {
			out = append(out, r.Price)
		}
		for _, q := range r.InventoryOptions {
			out = append(out, q.NightlyPrice)
		}
	}
	slices.Sort(out)
	return out
}

func wantRooms(t *testing.T, rooms []RoomType, count int, prices ...float64) {
	t.Helper()
	if len(rooms) != count {
		t.Errorf("got %d rooms, want %d: %+v", len(rooms), count, rooms)
	}
	if got := quotePrices(rooms); !slices.Equal(got, prices) {
		t.Errorf("quotes = %v, want %v: none lost, none doubled", got, prices)
	}
}

func TestMergeRoomTypes_JoinsOneRoomUnderTwoNames(t *testing.T) {
	a := []RoomType{joinRoom("google_hotels", "Deluxe King Room", 100)}
	b := []RoomType{joinRoom("booking.com", "King Deluxe", 110)}
	merged := mergeRoomTypes(a, b)
	wantRooms(t, merged, 1, 100, 110)
	if merged[0].Price != 100 || merged[0].Provider != "google_hotels" {
		t.Errorf("headline = %v by %q, want the priced first room's own 100", merged[0].Price, merged[0].Provider)
	}
	wantRooms(t, mergeRoomTypes(b, a), 1, 100, 110)
}

// The first site asks 100 a night and 200 in all. Each case is what a second
// site asks for the same room, and the price the joined room then leads with.
func TestMergeRoomTypes_CheapestOfferLeads(t *testing.T) {
	ask := func(source, name string, night, total float64, taxed bool) RoomType {
		r := joinRoom(source, name, night)
		r.TotalPrice, r.ProviderURL, r.Board = total, "https://"+source+"/pinewood", source+" board"
		if taxed {
			r.TaxesFeesIncluded = &taxed
		}
		return r
	}
	first := ask("first.example", "Deluxe King Room", 100, 200, false)
	taxedFirst := ask("first.example", "Deluxe King Room", 100, 200, true)
	nightOnly := ask("first.example", "Deluxe King Room", 100, 0, false)
	second := func(night, total float64, taxed bool) RoomType {
		return ask("second.example", "King Deluxe", night, total, taxed)
	}
	dollars, totalOnly := second(90, 180, true), second(0, 80, false)
	dollars.Currency = "USD"
	for _, tc := range []struct {
		about  string
		base   RoomType
		others []RoomType
		night  float64
	}{
		{"cheaper", first, []RoomType{second(90, 180, false)}, 90},
		{"dearer", first, []RoomType{second(110, 220, false)}, 100},
		{"other currency", first, []RoomType{dollars}, 100},
		{"cheaper but not verified", taxedFirst, []RoomType{second(90, 180, false)}, 100},
		{"cheaper and verified", taxedFirst, []RoomType{second(90, 180, true)}, 90},
		{"the totals decide", first, []RoomType{second(95, 210, false)}, 100},
		{"only the nights compare", nightOnly, []RoomType{second(90, 180, false)}, 90},
		{"a night against a total", nightOnly, []RoomType{totalOnly}, 100},
		{"two cheaper rates", first, []RoomType{second(80, 160, false), second(90, 180, false)}, 80},
		{"a verified rate goes before a cheaper one", first, []RoomType{second(80, 160, false), second(90, 180, true)}, 90},
		{"rates that beat each other in turn", nightOnly, []RoomType{second(90, 200, false), second(95, 190, false), second(92, 0, false)}, 90},
	} {
		t.Run(tc.about, func(t *testing.T) {
			got := mergeRoomTypes([]RoomType{tc.base}, tc.others)
			slices.Reverse(tc.others)
			turned := mergeRoomTypes([]RoomType{tc.base}, tc.others)
			if len(got) != 1 || len(turned) != 1 {
				t.Fatalf("got %d and %d rooms, want one", len(got), len(turned))
			}
			if got[0].NightlyPrice != tc.night || turned[0].NightlyPrice != tc.night {
				t.Errorf("leads with %v, and %v the other way round; want %v", got[0].NightlyPrice, turned[0].NightlyPrice, tc.night)
			}
			seller := got[0].Provider
			if (seller == "first.example") != (tc.night == 100) || got[0].ProviderURL != "https://"+seller+"/pinewood" || got[0].Board != seller+" board" {
				t.Errorf("seller %q, link %q and board %q do not go with %v", seller, got[0].ProviderURL, got[0].Board, tc.night)
			}
			if own := got[0].OwnFacts(); own.Provider != "first.example" || own.NightlyPrice != 100 {
				t.Errorf("own facts = %+v, want the first site's row", own)
			}
			if n := len(got[0].InventoryOptions); n != 1+len(tc.others) {
				t.Errorf("%d quotes, want %d", n, 1+len(tc.others))
			}
		})
	}
}

// The rooms table and the watches print Price. Some sites put the stay total
// there, so a cheaper night must not make them print more than before.
func TestMergeRoomTypes_LeadNeverPrintsMore(t *testing.T) {
	for _, tc := range []struct{ printed, night, want float64 }{{190, 95, 100}, {100, 95, 100}, {95, 95, 95}, {0, 95, 100}} {
		donor := joinRoom("serpapi", "King Deluxe", tc.night)
		donor.Price = tc.printed
		got := mergeRoomTypes([]RoomType{joinRoom("google_hotels", "Deluxe King Room", 100)}, []RoomType{donor})[0]
		if tookOver := got.Provider == "serpapi"; got.Price != tc.want || tookOver != (tc.printed > 0 && tc.printed <= 100) {
			t.Errorf("donor printing %v for %v a night: room prints %v by %s", tc.printed, tc.night, got.Price, got.Provider)
		}
	}
}

func TestMergeRoomTypes_OneNameWithOtherFactsStaysApart(t *testing.T) {
	a := []RoomType{sized(joinRoom("google_hotels", "Deluxe Room", 100), "1 king bed", 30)}
	b := []RoomType{sized(joinRoom("booking.com", "Deluxe Room", 90), "2 twin beds", 22)}
	for _, merged := range [][]RoomType{mergeRoomTypes(a, b), mergeRoomTypes(b, a)} {
		wantRooms(t, merged, 2, 90, 100)
		for _, r := range merged {
			if king := r.Source == "google_hotels"; king != (r.BedType == "1 king bed") || king != (r.SizeM2 == 30) {
				t.Errorf("%s has bed %q and %v m2: facts of the other room", r.Source, r.BedType, r.SizeM2)
			}
		}
	}
}

func TestMergeRoomTypes_StaysApartWhenNotSure(t *testing.T) {
	cityView := joinRoom("booking.com", "Deluxe King Room", 90)
	cityView.Name = "Deluxe King Room, City View"
	for name, pair := range map[string][2]RoomType{
		"unread word":   {joinRoom("google_hotels", "Deluxe Room", 100), joinRoom("booking.com", "Deluxe Room Kestrel", 90)},
		"one-side view": {joinRoom("google_hotels", "Deluxe King Room", 100), cityView},
		// trvl guesses "2 twin beds" from this name; the seller promised either.
		"guessed bed": {
			joinRoom("google_hotels", "Deluxe Twin Room", 100),
			sized(joinRoom("booking.com", "Deluxe Double or Twin Room", 90), extractBedType("Deluxe Double or Twin Room"), 0),
		},
	} {
		t.Run(name, func(t *testing.T) {
			wantRooms(t, mergeRoomTypes([]RoomType{pair[0]}, []RoomType{pair[1]}), 2, 90, 100)
			wantRooms(t, mergeRoomTypes([]RoomType{pair[1]}, []RoomType{pair[0]}), 2, 90, 100)
		})
	}
}

// Two rates of one room are one candidate, on either side (#828).
func TestMergeRoomTypes_RatesOfOneRoomFoldTogether(t *testing.T) {
	yes := true
	breakfast := joinRoom("booking.com", "King Deluxe", 110)
	breakfast.BreakfastIncluded = &yes
	one := []RoomType{joinRoom("google_hotels", "Deluxe King Room", 100)}
	rates := []RoomType{joinRoom("booking.com", "King Deluxe", 90), breakfast}
	wantRooms(t, mergeRoomTypes(one, rates), 1, 90, 100, 110)

	merged := mergeRoomTypes(rates, one)
	wantRooms(t, merged, 2, 90, 100, 110) // rates of one seller are not joined here
	if len(merged[0].InventoryOptions) != 2 {
		t.Errorf("first rate has %d quotes, want the other seller's beside its own", len(merged[0].InventoryOptions))
	}
}

// 22 m2 fits both 20 and 24, which do not fit each other: joining either would
// be a guess, whichever list comes first.
func TestMergeRoomTypes_SecondCandidateKeepsRoomsApart(t *testing.T) {
	two := []RoomType{
		sized(joinRoom("google_hotels", "Deluxe King Room", 100), "", 20),
		sized(joinRoom("google_hotels", "King Deluxe", 120), "", 24),
	}
	one := []RoomType{sized(joinRoom("booking.com", "Deluxe King Room", 90), "", 22)}
	wantRooms(t, mergeRoomTypes(two, one), 3, 90, 100, 120)
	wantRooms(t, mergeRoomTypes(one, two), 3, 90, 100, 120)
}

// A third seller is compared with what each earlier seller wrote.
func TestMergeRoomTypes_LaterMergeUsesTheOriginals(t *testing.T) {
	unpriced := joinRoom("google_hotels", "Deluxe King Room", 0)
	second := sized(joinRoom("serpapi", "King Deluxe", 90), "", 20)
	first := mergeRoomTypes([]RoomType{unpriced}, []RoomType{second})
	wantRooms(t, first, 1, 0, 90)

	wantRooms(t, mergeRoomTypes(first, []RoomType{joinRoom("booking.com", "Deluxe Room, 1 King Bed", 95)}), 1, 0, 90, 95)
	// The first seller gave no size; the second one's contradicts.
	wantRooms(t, mergeRoomTypes(first, []RoomType{sized(joinRoom("booking.com", "Deluxe King Room", 95), "", 30)}), 2, 0, 90, 95)
}

// A room list that was merged before brings every seller's quote along.
func TestMergeRoomTypes_FoldedRoomKeepsAllItsQuotes(t *testing.T) {
	merged := mergeRoomTypes(
		[]RoomType{joinRoom("serpapi", "King Deluxe", 90)},
		[]RoomType{joinRoom("booking.com", "Deluxe King Room", 95)})
	wantRooms(t, mergeRoomTypes([]RoomType{joinRoom("google_hotels", "Deluxe Room, 1 King Bed", 100)}, merged), 1, 90, 95, 100)
}

// A room for two and a room for four are two rooms, but only where the seller
// says so: a number that may be the one searched for is no limit.
func TestMergeRoomTypes_StatedGuestLimitSeparates(t *testing.T) {
	relay := func(guests string) []RoomType {
		rooms, _ := parseGoogleRoomDetail([]byte(`{"rooms":[{"roomName":"Deluxe King Room","maxOccupancy":`+guests+`,"nightlyRate":{"amount":100,"currency":"EUR"}}]}`), "EUR")
		return rooms
	}
	page := func(text string) []RoomType {
		return []RoomType{roomTypeFromBookingOffer(bookingRoomOffer{
			Name: "King Deluxe", Price: 90, Currency: "EUR", Description: text, MaxGuests: extractMaxGuests(text),
		}, "", "EUR")}
	}
	for _, tc := range []struct {
		limit, text string
		rooms       int
	}{
		{"2", "Accommodates 4 guests.", 2},
		{"2", "Accommodates 2 guests.", 1},
		{"2", "Price for 4 adults.", 1},
		{"2", "", 1},
		{"0", "Accommodates 4 guests.", 1},
	} {
		if got := mergeRoomTypes(relay(tc.limit), page(tc.text)); len(got) != tc.rooms {
			t.Errorf("limit %s against %q: %d rooms, want %d: %+v", tc.limit, tc.text, len(got), tc.rooms, got)
		}
	}
}

func TestStatedGuestLimitGoesBeforeTheSearchNumber(t *testing.T) {
	const text = "Price for 2 adults. Accommodates 4 guests."
	if n, stated := extractMaxGuests(text), statesGuestLimit(text); n != 4 || !stated {
		t.Errorf("limit %d, stated %v; want 4 and true", n, stated)
	}
}

func TestMergeRoomTypes_InventedNamesAreNoEvidence(t *testing.T) {
	property := joinRoom("google_hotels", "Superior King Room", 80)
	property.MatchConfidence = models.RoomInventoryMatchPropertyLevelOnly
	similar := joinRoom("google_hotels", "Standard Room", 80)
	similar.MatchConfidence = models.RoomInventoryMatchSimilar
	partner := partnersToRoomTypes([]models.ProviderPrice{
		{Provider: "Expedia", Price: 80, NightlyPrice: 80, Currency: "EUR", PriceBasis: models.PriceBasisRoomNightly},
	}, "EUR")[0]
	if partner.MatchConfidence != models.RoomInventoryMatchExact {
		t.Fatalf("partner rate is %q; the case needs an exact one", partner.MatchConfidence)
	}
	for name, row := range map[string]RoomType{"property level": property, "similar": similar, "exact partner rate": partner} {
		t.Run(name, func(t *testing.T) {
			other := joinRoom("booking.com", row.Name, 90)
			merged := mergeRoomTypes([]RoomType{row}, []RoomType{other})
			wantRooms(t, merged, 2, 80, 90)
			if len(merged[0].InventoryOptions) != 0 || merged[0].Name != row.Name {
				t.Errorf("row changed: %+v", merged[0])
			}
		})
	}
}
