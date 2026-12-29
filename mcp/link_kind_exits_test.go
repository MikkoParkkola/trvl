package mcp

import (
	"testing"
	"time"

	"github.com/MikkoParkkola/trvl/internal/hotels"
	"github.com/MikkoParkkola/trvl/internal/models"
)

// MIK-11197: the hotel candidate and the verified room rate in an MCP answer
// say what their link opens.
func TestAccommodationCandidateLabelsItsLink(t *testing.T) {
	hotel := models.HotelResult{
		Name: "Hotel Three", HotelID: "h3",
		BookingURL: "https://www.google.com/travel/hotels/Rome?q=hotel",
	}
	got := accommodationCandidateFromHotel(hotel)
	if got.BookingURLKind != models.BookingURLSearch {
		t.Errorf("kind = %q, want search for a Google Travel list page", got.BookingURLKind)
	}
	if bare := accommodationCandidateFromHotel(models.HotelResult{Name: "No link"}); bare.BookingURLKind != "" {
		t.Errorf("no link, yet kind %q", bare.BookingURLKind)
	}
}

func TestVerifiedRateLabelsItsLink(t *testing.T) {
	now := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	room := hotels.RoomType{
		Name: "Twin", Price: 150, NightlyPrice: 150, TotalPrice: 300, Currency: "EUR", Provider: "Booking.com",
		ProviderURL: "https://www.booking.com/hotel/it/three.html?checkin=2026-07-01&checkout=2026-07-03",
	}
	three := models.HotelResult{Name: "Hotel Three"}
	v := verifiedRateOf(leadingRates(three, []hotels.RoomType{room}, models.AccommodationNeed{}, now), now)
	if v == nil || v.BookingURLKind != models.BookingURLOffer {
		t.Fatalf("rate = %+v, want kind offer for a dated Booking.com property page", v)
	}
	room.ProviderURL = ""
	if v := verifiedRateOf(leadingRates(three, []hotels.RoomType{room}, models.AccommodationNeed{}, now), now); v == nil || v.BookingURLKind != "" {
		t.Errorf("no link, yet rate = %+v", v)
	}
}
