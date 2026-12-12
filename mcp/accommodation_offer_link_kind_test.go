package mcp

import (
	"testing"
	"time"

	"github.com/MikkoParkkola/trvl/internal/hotels"
	"github.com/MikkoParkkola/trvl/internal/models"
)

// MIK-11197: an accommodation offer with a provider link says what it opens.
func TestAccommodationOfferLabelsItsLink(t *testing.T) {
	need := models.AccommodationNeed{CheckIn: "2026-07-01", CheckOut: "2026-07-03", Adults: 2, Rooms: 1, Currency: "EUR"}
	hotel := models.HotelResult{Name: "Hotel Two", HotelID: "hotel-two"}
	rooms := []hotels.RoomType{
		{Name: "Standard", Price: 100, NightlyPrice: 100, TotalPrice: 200, Currency: "EUR", Provider: "Booking.com",
			ProviderURL: "https://www.booking.com/hotel/fr/two.html?checkin=2026-07-01&checkout=2026-07-03",
			MaxGuests:   2, MatchConfidence: models.RoomInventoryMatchExact},
	}
	offers := accommodationOffersFromRooms(hotel, rooms, need, time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC))
	if len(offers) != 1 {
		t.Fatalf("offers = %d, want 1", len(offers))
	}
	if offers[0].ProviderURL == "" {
		t.Fatal("offer lost its link; the test needs one")
	}
	if offers[0].BookingURLKind != models.BookingURLOffer {
		t.Errorf("kind = %q, want offer for a dated Booking.com property page", offers[0].BookingURLKind)
	}
}
