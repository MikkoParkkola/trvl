package hotels

import (
	"context"
	"net/http"
	"sync/atomic"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/models"
	"github.com/MikkoParkkola/trvl/internal/serpapi"
)

// TestRoomFallbacksSkipWhenBookingRoomVerified pins #828: a verified
// Booking.com room fetched at the start of the lookup spares the metered
// SerpAPI search and the Agoda lookup; an unverified one does not.
func TestRoomFallbacksSkipWhenBookingRoomVerified(t *testing.T) {
	const rawID = "0x133b6ab82c204df7:0x437369f021e5e869"
	yes := true
	verified := RoomType{Name: "Double Room", Price: 150, NightlyPrice: 150, TotalPrice: 300,
		TaxesFeesIncluded: &yes, Currency: "EUR", Provider: "Booking.com", Source: "booking.com"}
	unverified := RoomType{Name: "Double Room", Price: 150, Currency: "EUR",
		Provider: "Booking.com", Source: "booking.com"}
	cases := []struct {
		name           string
		booking        RoomType
		serp           *serpapi.Response
		wantSerp       bool
		wantAgoda      bool
		wantVerifiedBk bool
	}{
		{"verified booking room", verified, &serpapi.Response{}, false, false, true},
		{"unverified booking room", unverified, &serpapi.Response{}, true, true, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			useTestDefaultClient(t, http.NotFoundHandler())

			var serpCalls, agodaCalls atomic.Int32
			origKey, origResolve := serpapiAPIKeyFunc, serpapiResolveGoogleMapsPlaceFunc
			origSearch, origDetails := serpapiSearchHotelsFunc, serpapiGetPropertyDetailsFunc
			t.Cleanup(func() {
				serpapiAPIKeyFunc, serpapiResolveGoogleMapsPlaceFunc = origKey, origResolve
				serpapiSearchHotelsFunc, serpapiGetPropertyDetailsFunc = origSearch, origDetails
			})
			serpapiAPIKeyFunc = func() string { return "test-key" }
			serpapiResolveGoogleMapsPlaceFunc = func(context.Context, string) (*serpapi.MapsPlace, error) {
				return &serpapi.MapsPlace{
					Title:   "Hotel Continental Mare",
					Address: "Via Baldassarre Cossa, 25, 80074 Ischia NA, Italy",
					DataID:  rawID,
				}, nil
			}
			serpapiSearchHotelsFunc = func(context.Context, serpapi.SearchOptions) (*serpapi.Response, error) {
				serpCalls.Add(1)
				return tc.serp, nil
			}
			serpapiGetPropertyDetailsFunc = func(context.Context, serpapi.SearchOptions, string) (*serpapi.Hotel, error) {
				return nil, nil
			}

			// Count the room lookup's own Agoda fallback. Agoda's real
			// client stays off (TestMain), so the search-page fallback's
			// hotel search does not reach it either.
			origAgoda := agodaRoomLevelFn
			agodaRoomLevelFn = func(context.Context, RoomSearchOptions) ([]RoomType, string) {
				agodaCalls.Add(1)
				return nil, ""
			}
			t.Cleanup(func() { agodaRoomLevelFn = origAgoda })

			origFetch := FetchBookingRooms
			FetchBookingRooms = func(context.Context, string, string, string, string) ([]RoomType, error) {
				return []RoomType{tc.booking}, nil
			}
			t.Cleanup(func() { FetchBookingRooms = origFetch })

			av, err := GetRoomAvailabilityWithOpts(context.Background(), RoomSearchOptions{
				HotelID: rawID, Location: "Ischia", LocationKind: LocationArea,
				CheckIn: "2026-11-18", CheckOut: "2026-11-20", Currency: "EUR",
				BookingURL: "https://www.booking.com/hotel/it/x.html",
			})
			if err != nil {
				t.Fatalf("GetRoomAvailabilityWithOpts: %v", err)
			}
			// Each fallback is checked on its own: one gate broken alone must fail.
			if got := serpCalls.Load() > 0; got != tc.wantSerp {
				t.Errorf("serpapi called = %v (%d calls), want %v", got, serpCalls.Load(), tc.wantSerp)
			}
			if got := agodaCalls.Load() > 0; got != tc.wantAgoda {
				t.Errorf("agoda called = %v (%d calls), want %v", got, agodaCalls.Load(), tc.wantAgoda)
			}
			// Skipping the fallbacks must not drop the Booking.com room.
			found := false
			for _, r := range av.Rooms {
				if r.Source == "booking.com" && r.Name == "Double Room" {
					found = true
				}
			}
			if !found {
				t.Errorf("Booking.com room missing from result rooms %+v", av.Rooms)
			}
			if tc.wantVerifiedBk && !hasVerifiedRoom(av.Rooms) {
				t.Errorf("result has no verified room; want the Booking.com room verified")
			}
		})
	}
}

// TestMergeRoomTypesKeepsEveryBookingRateOfOneRoom: two Booking.com rates for
// the same room name both land on the matched Google room. The second must
// not replace the first, or a verified rate seen by the fallback gates would
// vanish from the result (#828 review).
func TestMergeRoomTypesKeepsEveryBookingRateOfOneRoom(t *testing.T) {
	yes := true
	flexible := RoomType{Name: "Double Room", Price: 150, NightlyPrice: 150, TotalPrice: 300, TaxesFeesIncluded: &yes,
		Currency: "EUR", Provider: "Booking.com", Source: "booking.com", RatePlanName: "Flexible"}
	nonRef := RoomType{Name: "Double Room", Price: 120, Currency: "EUR", Provider: "Booking.com", Source: "booking.com", RatePlanName: "Non-refundable"}
	totalOnly := RoomType{Name: "Double Room", TotalPrice: 260, Currency: "EUR", Provider: "Booking.com", Source: "booking.com", RatePlanName: "Package"}

	rateNames := func(r RoomType) map[string]int {
		n := map[string]int{}
		for _, q := range r.InventoryOptions {
			n[q.Provider+"/"+q.ProviderRateName]++
		}
		return n
	}

	t.Run("priced google room keeps its quote once and every booking rate", func(t *testing.T) {
		google := []RoomType{{Name: " Double Room ", Price: 140, Currency: "EUR", Source: "google_hotels", Provider: "Google Hotels"}}
		merged := mergeRoomTypes(google, []RoomType{flexible, nonRef})
		if len(merged) != 1 {
			t.Fatalf("merged %d rooms, want 1", len(merged))
		}
		got := rateNames(merged[0])
		want := map[string]int{"Google Hotels/": 1, "Booking.com/Flexible": 1, "Booking.com/Non-refundable": 1}
		for k, v := range want {
			if got[k] != v {
				t.Fatalf("options = %v, want %v", got, want)
			}
		}
		if len(merged[0].InventoryOptions) != 3 {
			t.Fatalf("options = %v, want exactly 3", got)
		}
		if merged[0].Price != 140 || merged[0].Provider != "Google Hotels" {
			t.Fatalf("priced Google room changed its own quote: %+v", merged[0])
		}
		if !hasVerifiedRoom(merged) {
			t.Fatal("verified Booking.com rate lost in merge")
		}
	})

	t.Run("unpriced google room adopts a later verified nightly rate over an earlier total-only one", func(t *testing.T) {
		google := []RoomType{{Name: "Double Room", Source: "google_hotels"}}
		merged := mergeRoomTypes(google, []RoomType{totalOnly, flexible, nonRef})
		if merged[0].RatePlanName != "Flexible" || merged[0].NightlyPrice != 150 {
			t.Fatalf("adopted %q (nightly %v), want the verified Flexible rate", merged[0].RatePlanName, merged[0].NightlyPrice)
		}
		if got := rateNames(merged[0]); got["Booking.com/Package"] != 1 || got["Booking.com/Non-refundable"] != 1 || got["Booking.com/Flexible"] != 1 {
			t.Fatalf("options = %v, want all three Booking.com rates", got)
		}
	})

	// The adopted quote must not come back as an extra Booking.com option
	// under the Google room's spelling of the name (#890).
	t.Run("unpriced google room with spaced name lists each booking rate once", func(t *testing.T) {
		google := []RoomType{{Name: " Double Room ", Source: "google_hotels"}}
		merged := mergeRoomTypes(google, []RoomType{flexible, nonRef})
		if len(merged) != 1 {
			t.Fatalf("merged %d rooms, want 1", len(merged))
		}
		booking := 0
		for _, q := range merged[0].InventoryOptions {
			if q.Provider == "Booking.com" {
				booking++
			}
		}
		if got := rateNames(merged[0]); booking != 2 || got["Booking.com/Flexible"] != 1 || got["Booking.com/Non-refundable"] != 1 {
			t.Fatalf("options = %v (%d Booking.com), want Flexible and Non-refundable once each", got, booking)
		}
	})
}

// TestAppendRoomInventoryOptionDistinctRates: quotes that share every display
// field are still different rates when their rate IDs or boards differ, and a
// verified one never overwrites a different rate (#890). Without IDs or boards
// on both sides the old duplicate rule holds.
func TestAppendRoomInventoryOptionDistinctRates(t *testing.T) {
	yes := true
	base := RoomType{Name: "Double Room", NightlyPrice: 150, TotalPrice: 300, Currency: "EUR", Provider: "Booking.com", RatePlanName: "Standard"}
	with := func(rateID, board string, verified bool) models.RoomInventoryQuote {
		r := base
		r.RateID, r.Board = rateID, board
		if verified {
			r.TaxesFeesIncluded = &yes
		}
		return roomInventoryQuote(r)
	}

	if opts := appendRoomInventoryOption([]models.RoomInventoryQuote{with("A", "", false)}, with("B", "", false)); len(opts) != 2 {
		t.Fatalf("different rate IDs merged: %+v", opts)
	}
	original := []models.RoomInventoryQuote{with("A", "", false)}
	opts := appendRoomInventoryOption(original, with("B", "", true))
	if len(opts) != 2 || opts[0].RateID != "A" || opts[1].RateID != "B" {
		t.Fatalf("verified rate B overwrote rate A: %+v", opts)
	}
	if opts := appendRoomInventoryOption([]models.RoomInventoryQuote{with("", "Room only", false)}, with("", "Breakfast included", false)); len(opts) != 2 {
		t.Fatalf("different boards merged: %+v", opts)
	}
	// One side without an ID or board is the same rate seen twice.
	opts = appendRoomInventoryOption([]models.RoomInventoryQuote{with("", "", false)}, with("A", "Room only", true))
	if len(opts) != 1 || !verifiedHeadline(opts[0]) {
		t.Fatalf("same rate with and without an ID, want one verified quote: %+v", opts)
	}
	if opts := appendRoomInventoryOption([]models.RoomInventoryQuote{with("A", "", false)}, with("A", "", false)); len(opts) != 1 {
		t.Fatalf("same rate ID listed twice: %+v", opts)
	}
	if opts := appendRoomInventoryOption([]models.RoomInventoryQuote{with("A", "", false)}, with("a", "", false)); len(opts) != 2 {
		t.Fatalf("rate IDs differing only in case merged: %+v", opts)
	}
	// A verified quote with no board replacing its unverified twin keeps the
	// board the twin knew, so a later rate with another board stays separate.
	opts = appendRoomInventoryOption([]models.RoomInventoryQuote{with("", "Room only", false)}, with("", "", true))
	if len(opts) != 1 || opts[0].Board != "Room only" || !verifiedHeadline(opts[0]) {
		t.Fatalf("verified replacement lost the known board: %+v", opts)
	}
	if opts = appendRoomInventoryOption(opts, with("", "Breakfast included", false)); len(opts) != 2 {
		t.Fatalf("rate with another board dropped after the replacement: %+v", opts)
	}

	// A verified quote that fits two listed rates stays separate and never
	// lends its verification to either.
	two := []models.RoomInventoryQuote{with("", "Room only", false), with("", "Breakfast included", false)}
	opts = appendRoomInventoryOption(two, with("", "", true))
	if len(opts) != 3 || verifiedHeadline(opts[0]) || verifiedHeadline(opts[1]) || opts[0].Board != "Room only" || opts[1].Board != "Breakfast included" {
		t.Fatalf("ambiguous verified quote was pinned to a listed rate: %+v", opts)
	}
	// The kept verified record gains a rate ID only the later twin carried.
	opts = appendRoomInventoryOption([]models.RoomInventoryQuote{with("", "", true)}, with("A", "", false))
	if len(opts) != 1 || opts[0].RateID != "A" || !verifiedHeadline(opts[0]) {
		t.Fatalf("verified record did not keep the twin's rate ID: %+v", opts)
	}
	// Opposite breakfast flags are two rates even with no board or ID.
	no := false
	withBreakfast, without := with("", "", false), with("", "", false)
	withBreakfast.BreakfastIncluded, without.BreakfastIncluded = &yes, &no
	if opts := appendRoomInventoryOption([]models.RoomInventoryQuote{without}, withBreakfast); len(opts) != 2 {
		t.Fatalf("opposite breakfast terms merged: %+v", opts)
	}
	// Rate IDs are opaque: surrounding spaces make a different ID.
	if opts := appendRoomInventoryOption([]models.RoomInventoryQuote{with("A", "", false)}, with(" A", "", false)); len(opts) != 2 {
		t.Fatalf("rate IDs differing in spaces merged: %+v", opts)
	}
	// A verified quote with rate ID A lands on rate A, not on an earlier
	// record that left the ID out.
	opts = appendRoomInventoryOption([]models.RoomInventoryQuote{with("", "", false), with("A", "", false)}, with("A", "", true))
	if len(opts) != 2 || verifiedHeadline(opts[0]) || !verifiedHeadline(opts[1]) || opts[1].RateID != "A" {
		t.Fatalf("verified rate A did not replace its exact twin: %+v", opts)
	}
}

// TestAppendRoomInventoryOptionKeepsVerifiedDuplicate: the same rate seen
// twice, first without and then with taxes included, keeps the verified one.
func TestAppendRoomInventoryOptionKeepsVerifiedDuplicate(t *testing.T) {
	yes := true
	plain := roomInventoryQuote(RoomType{Name: "Double Room", NightlyPrice: 150, TotalPrice: 300, Currency: "EUR", Provider: "Booking.com"})
	verified := roomInventoryQuote(RoomType{Name: "Double Room", NightlyPrice: 150, TotalPrice: 300, TaxesFeesIncluded: &yes, Currency: "EUR", Provider: "Booking.com"})
	opts := appendRoomInventoryOption(nil, plain)
	opts = appendRoomInventoryOption(opts, verified)
	if len(opts) != 1 || !verifiedHeadline(opts[0]) {
		t.Fatalf("options = %+v, want one verified quote", opts)
	}
	opts = appendRoomInventoryOption(opts, plain)
	if len(opts) != 1 || !verifiedHeadline(opts[0]) {
		t.Fatalf("a later unverified duplicate replaced the verified quote: %+v", opts)
	}
}

// TestAppendRoomInventoryOptionVerifiedTotalAndNoAliasing: a verified stay
// total with no nightly rate also replaces its unverified twin, and the swap
// never writes into the caller's slice.
func TestAppendRoomInventoryOptionVerifiedTotalAndNoAliasing(t *testing.T) {
	yes := true
	plain := roomInventoryQuote(RoomType{Name: "Suite", TotalPrice: 500, Currency: "EUR", Provider: "Booking.com"})
	verified := roomInventoryQuote(RoomType{Name: "Suite", TotalPrice: 500, TaxesFeesIncluded: &yes, Currency: "EUR", Provider: "Booking.com"})
	original := []models.RoomInventoryQuote{plain}
	got := appendRoomInventoryOption(original, verified)
	if len(got) != 1 || got[0].PriceConfidence != models.PriceConfidenceVerified {
		t.Fatalf("options = %+v, want the verified stay total", got)
	}
	if original[0].PriceConfidence == models.PriceConfidenceVerified {
		t.Fatal("the caller's slice was modified")
	}
}
