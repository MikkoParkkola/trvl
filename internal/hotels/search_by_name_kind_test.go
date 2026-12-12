package hotels

import (
	"context"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/models"
)

// MIK-11197: a hotel found by name carries the link's kind, like a hotel found
// by area. The Booking.com row has a property page with the stay's dates.
func TestSearchHotelsByName_LabelsTheLink(t *testing.T) {
	serveGooglePage(t, hotelWithPrice{"Hotel Imperial", 300})
	withBookingResult(t, models.HotelResult{
		Name: "Hotel Imperial", HotelID: "9001", Price: 280, Currency: "USD",
		Lat: 48.2, Lon: 16.37,
		BookingURL: "https://www.booking.com/hotel/at/imperial.html?checkin=" + lookupCheckIn + "&checkout=" + lookupCheckOut,
	})
	seedGeo(t, "Hotel Imperial, Vienna")

	got, _, err := SearchHotelsByName(context.Background(), "Hotel Imperial", "Vienna", lookupCheckIn, lookupCheckOut, "USD")
	if err != nil {
		t.Fatal(err)
	}
	linked := 0
	for _, h := range got {
		if h.BookingURL == "" {
			continue
		}
		linked++
		if h.BookingURLKind == "" {
			t.Errorf("%s: link %q has no booking_url_kind", h.Name, h.BookingURL)
		}
	}
	if linked == 0 {
		t.Fatalf("no matched hotel carried a link: %v", hotelNames(got))
	}
}
