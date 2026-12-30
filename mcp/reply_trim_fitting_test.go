package mcp

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/MikkoParkkola/trvl/internal/hotels"
	"github.com/MikkoParkkola/trvl/internal/models"
)

// MIK-12057: trimming an over-budget search_hotels_with_details reply must keep
// the room that best fits the wishes, keep verified_rate on a fitting room, and
// trim a single room's rate list rather than error. These exercise
// fitHotelDetailsReply directly, as the tool does, so the trim is tested without
// the stub plumbing of the integration path.

var trimStay = models.AccommodationNeed{CheckIn: "2027-03-10", CheckOut: "2027-03-15", Currency: "EUR", FreeCancellationRequired: true}

func trimReq() hotelSearchRequest {
	return hotelSearchRequest{Location: "Vienna", CheckIn: "2027-03-10", CheckOut: "2027-03-15",
		Options: hotels.HotelSearchOptions{Currency: "EUR"}}
}

// fitTrim prices the hotels (as the tool does before trimming) and returns the
// trimmed reply.
func fitTrim(t *testing.T, hotelsIn ...hotelWithDetails) (hotelDetailsSearchResponse, error) {
	t.Helper()
	for i := range hotelsIn {
		hotelsIn[i].checkedAt = time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
		hotelsIn[i].priceRooms(trimStay)
	}
	_, data, err := fitHotelDetailsReply(trimReq(), &models.HotelSearchResult{Success: true, Count: len(hotelsIn)}, trimStay, hotelsIn)
	if err != nil {
		return hotelDetailsSearchResponse{}, err
	}
	resp, ok := data.(hotelDetailsSearchResponse)
	if !ok {
		t.Fatalf("reply is %T, want hotelDetailsSearchResponse", data)
	}
	return resp, nil
}

func inn(name, id string, rooms []hotels.RoomType) hotelWithDetails {
	return hotelWithDetails{HotelResult: models.HotelResult{Name: name, HotelID: id, Currency: "EUR"}, RoomTypes: rooms}
}

// padRoom is a priced room whose description pads the reply toward the budget.
func padRoom(name string, price float64, free *bool, pad int) hotels.RoomType {
	return hotels.RoomType{
		Name: name, Price: price, TotalPrice: price, TaxesFeesIncluded: yes, Currency: "EUR",
		Provider: "booking", ProviderURL: "https://www.booking.com/hotel/at/harbour-inn.html",
		MaxGuests: 2, Refundable: free, FreeCancellation: free, Description: strings.Repeat("r", pad),
	}
}

func roomNames(h hotelWithDetails) []string {
	names := make([]string, len(h.RoomTypes))
	for i, r := range h.RoomTypes {
		names[i] = r.Name
	}
	return names
}

func offerRoomNames(h hotelWithDetails) []string {
	names := make([]string, len(h.AccommodationOffers))
	for i, o := range h.AccommodationOffers {
		names[i] = o.RoomName
	}
	return names
}

// TRIM.1: the wish-matching room is the priciest. Trimming must keep it, keep
// verified_rate on it, and leave no offer naming a cut room.
func TestTrimKeepsTheWishMatchingRoom(t *testing.T) {
	const pad = 30000 // two rooms exceed the budget even without the JSON copy
	rooms := []hotels.RoomType{
		padRoom("Fjord Suite", 420, yes, pad),     // priciest AND the only free-cancellation room
		padRoom("Courtyard Double", 180, no, pad), // cheaper, no free cancellation
	}
	resp, err := fitTrim(t, inn("Harbour Inn", "harbour", rooms))
	if err != nil {
		t.Fatalf("fitHotelDetailsReply: %v", err)
	}
	kept := resp.Hotels[0]
	if !slices.Contains(roomNames(kept), "Fjord Suite") {
		t.Errorf("trim dropped the wish-matching room; kept %v", roomNames(kept))
	}
	if kept.VerifiedRate == nil || kept.VerifiedRate.RoomName != "Fjord Suite" {
		t.Errorf("verified_rate = %+v, want it on Fjord Suite", kept.VerifiedRate)
	}
	for _, name := range offerRoomNames(kept) {
		if !slices.Contains(roomNames(kept), name) {
			t.Errorf("offer %q names a room the cut removed; rooms %v", name, roomNames(kept))
		}
	}
}

// TRIM.1 multi-hotel: the hotel with the most rooms (the one that gets cut) is
// not first, so a pin computed for the wrong hotel would show. Both hotels must
// survive the cut, so the assertions cannot pass by the big hotel being dropped.
func TestTrimPinsTheCutHotelsOwnLeadingRoom(t *testing.T) {
	const pad = 15000 // three rooms in the big hotel overflow; a room cut (not a hotel drop) fits
	small := inn("Pier Lodge", "pier", []hotels.RoomType{padRoom("Pier Single", 95, no, pad)})
	big := inn("Harbour Inn", "harbour", []hotels.RoomType{
		padRoom("Fjord Suite", 420, yes, pad), // priciest AND only free-cancellation room of the big hotel
		padRoom("Courtyard Double", 180, no, pad),
		padRoom("Garden Twin", 150, no, pad),
	})
	resp, err := fitTrim(t, small, big)
	if err != nil {
		t.Fatalf("fitHotelDetailsReply: %v", err)
	}
	var harbour *hotelWithDetails
	for i := range resp.Hotels {
		if resp.Hotels[i].HotelID == "harbour" {
			harbour = &resp.Hotels[i]
		}
	}
	if harbour == nil {
		t.Fatal("trim dropped the big hotel instead of one of its rooms")
	}
	if len(harbour.RoomTypes) >= 3 {
		t.Errorf("big hotel kept all %d rooms; a spare room was not cut", len(harbour.RoomTypes))
	}
	if !slices.Contains(roomNames(*harbour), "Fjord Suite") {
		t.Errorf("trim dropped the big hotel's wish-matching room; kept %v", roomNames(*harbour))
	}
	if harbour.VerifiedRate == nil || harbour.VerifiedRate.RoomName != "Fjord Suite" {
		t.Errorf("big hotel verified_rate = %+v, want it on Fjord Suite", harbour.VerifiedRate)
	}
}

// equalRateRoom is one room whose rates are all identical and all fitting, so
// no rate ranks above another. A trim that leans on a strict worst-above-leader
// gap cannot drop any of them and errors; the budget still needs them trimmed.
func equalRateRoom(n int) hotels.RoomType {
	opts := make([]models.RoomInventoryQuote, n)
	for i := range opts {
		opts[i] = models.RoomInventoryQuote{
			Provider:           "Booking.com",
			ProviderRoomName:   "Deluxe King Room with City View and Balcony",
			ProviderRateName:   "Flexible rate with free cancellation and breakfast included",
			ProviderURL:        "https://www.booking.com/hotel/at/harbour-inn-vienna.html?rate=1234567890&aid=1234567",
			RateID:             "rate_identical_00000000000000000001",
			MatchConfidence:    models.RoomInventoryMatchExact,
			NightlyPrice:       400,
			TotalPrice:         2000,
			TaxesAndFees:       85,
			TaxesFeesIncluded:  yes,
			Currency:           "EUR",
			Refundable:         yes,
			FreeCancellation:   yes,
			CancellationPolicy: "Free cancellation before 2027-03-09 23:59; after that one night is charged",
			Board:              "Breakfast included",
			BreakfastIncluded:  yes,
			OccupancyAdults:    2,
			Rooms:              1,
			PriceBasis:         models.PriceBasisTaxInclusiveTotal,
			PriceConfidence:    models.PriceConfidenceVerified,
		}
	}
	return hotels.RoomType{
		Name: "Harbour Double", Price: 400, TotalPrice: 2000, TaxesFeesIncluded: yes, Currency: "EUR",
		Provider: "booking", ProviderURL: "https://www.booking.com/hotel/at/harbour-inn.html",
		MaxGuests: 2, InventoryOptions: opts,
	}
}

// Review round 2 (both reviewers): a room whose rates all rank equal must trim
// one rather than error at the budget floor.
func TestTrimTrimsARoomOfEqualRates(t *testing.T) {
	in := inn("Harbour Inn", "harbour", []hotels.RoomType{equalRateRoom(80)})
	resp, err := fitTrim(t, in)
	if err != nil {
		t.Fatalf("a room of equal rates errored instead of trimming one: %v", err)
	}
	kept := resp.Hotels[0]
	if kept.VerifiedRate == nil || kept.VerifiedRate.TotalPrice != 2000 {
		t.Errorf("verified_rate = %+v, want a 2000 rate kept", kept.VerifiedRate)
	}
	if n := len(kept.RoomTypes[0].InventoryOptions); n >= 80 {
		t.Errorf("inventory_options still %d; the equal rates were not trimmed", n)
	}
}

// Review round 2 (gpt MEDIUM @:105): three identical rooms merge into one group,
// so pinning every row behind verified_rate leaves nothing to drop and errors.
// A redundant room in the leading group may go as long as verified_rate stays.
func TestTrimDropsARedundantRoomInTheLeadingGroup(t *testing.T) {
	const pad = 18000 // three identical rooms overflow; two fit
	rooms := []hotels.RoomType{
		padRoom("Fjord Suite", 420, yes, pad),
		padRoom("Fjord Suite", 420, yes, pad),
		padRoom("Fjord Suite", 420, yes, pad),
	}
	resp, err := fitTrim(t, inn("Harbour Inn", "harbour", rooms))
	if err != nil {
		t.Fatalf("identical rooms errored instead of dropping a redundant one: %v", err)
	}
	kept := resp.Hotels[0]
	if len(kept.RoomTypes) >= 3 {
		t.Errorf("kept %d rooms; a redundant room in the leading group was not dropped", len(kept.RoomTypes))
	}
	if kept.VerifiedRate == nil || kept.VerifiedRate.RoomName != "Fjord Suite" {
		t.Errorf("verified_rate = %+v, want it on Fjord Suite", kept.VerifiedRate)
	}
}

// manyRateRoom is one room whose rates alone fill the reply. Exactly one rate is
// free-cancellation and it is the priciest and not first, so it leads only
// because it fits the wish — a price- or order-based trim cannot fake it.
func manyRateRoom(n, leadAt int) hotels.RoomType {
	opts := make([]models.RoomInventoryQuote, n)
	for i := range opts {
		fits := i == leadAt
		total := 1000 + float64(i)*2 // all cheaper than the leader
		if fits {
			total = 2000 // priciest
		}
		opts[i] = models.RoomInventoryQuote{
			Provider:           "Booking.com",
			ProviderRoomName:   "Deluxe King Room with City View and Balcony",
			ProviderRateName:   fmt.Sprintf("Rate plan %02d - breakfast and cancellation terms vary", i),
			ProviderURL:        "https://www.booking.com/hotel/at/harbour-inn-vienna.html?rate=1234567890&aid=1234567",
			RateID:             fmt.Sprintf("rate_%020d", i),
			MatchConfidence:    models.RoomInventoryMatchExact,
			NightlyPrice:       total / 5,
			TotalPrice:         total,
			TaxesAndFees:       85,
			TaxesFeesIncluded:  yes,
			Currency:           "EUR",
			Refundable:         boolPtr(fits),
			FreeCancellation:   boolPtr(fits),
			CancellationPolicy: "Free cancellation before 2027-03-09 23:59; after that one night is charged",
			Board:              "Breakfast included",
			BreakfastIncluded:  yes,
			OccupancyAdults:    2,
			Rooms:              1,
			PriceBasis:         models.PriceBasisTaxInclusiveTotal,
			PriceConfidence:    models.PriceConfidenceVerified,
		}
	}
	return hotels.RoomType{
		Name: "Harbour Double", Price: 200, TotalPrice: 1000, TaxesFeesIncluded: yes, Currency: "EUR",
		Provider: "booking", ProviderURL: "https://www.booking.com/hotel/at/harbour-inn.html",
		MaxGuests: 2, InventoryOptions: opts,
	}
}

// TRIM.2: one room with 40 rates (> the measured ~27 that overflow the budget).
// Trimming rebuilds from the kept rates so the reply fits; the leading
// (fitting) rate is never the one dropped, and cheaper non-fitting rates go.
func TestTrimTrimsASingleRoomsRates(t *testing.T) {
	const leadAt = 20
	in := inn("Harbour Inn", "harbour", []hotels.RoomType{manyRateRoom(40, leadAt)})
	orig := slices.Clone(in.RoomTypes[0].InventoryOptions)
	resp, err := fitTrim(t, in)
	if err != nil {
		t.Fatalf("single room over budget still errors: %v", err)
	}
	kept := resp.Hotels[0]
	if kept.VerifiedRate == nil || kept.VerifiedRate.TotalPrice != 2000 {
		t.Errorf("verified_rate = %+v, want the free-cancellation rate (total 2000)", kept.VerifiedRate)
	}
	if kept.RoomsOmitted != 0 {
		t.Errorf("rooms_omitted = %d on a rate-only trim, want 0", kept.RoomsOmitted)
	}
	if len(kept.RoomTypes) != 1 {
		t.Fatalf("hotel kept %d rooms, want 1", len(kept.RoomTypes))
	}
	ids := make([]string, len(kept.RoomTypes[0].InventoryOptions))
	for i, q := range kept.RoomTypes[0].InventoryOptions {
		ids[i] = q.RateID
	}
	if len(ids) >= 40 {
		t.Errorf("inventory_options still %d; the rate trim did not shrink the room", len(ids))
	}
	if !slices.Contains(ids, fmt.Sprintf("rate_%020d", leadAt)) {
		t.Errorf("the leading rate was dropped; kept %v", ids)
	}
	// Clone contract: the caller's original inventory must be untouched in
	// length, contents and order (a write through shared storage keeps the
	// length yet reorders or rewrites entries).
	got := in.RoomTypes[0].InventoryOptions
	if len(got) != len(orig) {
		t.Fatalf("trim mutated the caller's inventory: %d options, was %d", len(got), len(orig))
	}
	for i := range orig {
		if got[i].RateID != orig[i].RateID {
			t.Errorf("trim reordered or rewrote the caller's inventory at %d: %q, was %q", i, got[i].RateID, orig[i].RateID)
		}
	}
}

// TRIM.2 floor: when one room with one rate still overflows, the bounded-floor
// error stands — there is nothing left to drop.
func TestTrimFloorErrorsWhenOneRateStillOverflows(t *testing.T) {
	fat := manyRateRoom(1, 0)
	fat.Description = strings.Repeat("r", 60000)
	_, err := fitTrim(t, inn("Harbour Inn", "harbour", []hotels.RoomType{fat}))
	if err == nil {
		t.Fatal("want a bounded-floor error when one room with one rate overflows")
	}
}

// TRIM.3: a short reply is returned untrimmed.
func TestTrimLeavesShortReplyAlone(t *testing.T) {
	rooms := []hotels.RoomType{padRoom("Fjord Suite", 420, yes, 0), padRoom("Courtyard Double", 180, no, 0)}
	resp, err := fitTrim(t, inn("Harbour Inn", "harbour", rooms))
	if err != nil {
		t.Fatalf("fitHotelDetailsReply: %v", err)
	}
	kept := resp.Hotels[0]
	if len(kept.RoomTypes) != 2 || kept.RoomsOmitted != 0 {
		t.Errorf("short reply was trimmed: %d rooms, %d omitted", len(kept.RoomTypes), kept.RoomsOmitted)
	}
	if kept.VerifiedRate == nil || kept.VerifiedRate.RoomName != "Fjord Suite" {
		t.Errorf("verified_rate = %+v, want it on Fjord Suite", kept.VerifiedRate)
	}
}
