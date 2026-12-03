package hotels

import (
	"context"
	"net/http"
	"sync/atomic"
	"testing"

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
	google := []RoomType{{Name: "Double Room", Price: 140, Currency: "EUR", Source: "google_hotels", Provider: "Google Hotels"}}
	booking := []RoomType{
		{Name: "Double Room", Price: 150, NightlyPrice: 150, TotalPrice: 300, TaxesFeesIncluded: &yes,
			Currency: "EUR", Provider: "Booking.com", Source: "booking.com", RatePlanName: "Flexible"},
		{Name: "Double Room", Price: 120, Currency: "EUR", Provider: "Booking.com", Source: "booking.com", RatePlanName: "Non-refundable"},
	}
	if !hasVerifiedRoom(booking) {
		t.Fatal("fixture: the first Booking.com rate must be verified")
	}
	merged := mergeRoomTypes(google, booking)
	if len(merged) != 1 {
		t.Fatalf("merged %d rooms, want 1", len(merged))
	}
	if !hasVerifiedRoom(merged) {
		t.Fatalf("verified Booking.com rate lost in merge; options = %+v", merged[0].InventoryOptions)
	}
}
