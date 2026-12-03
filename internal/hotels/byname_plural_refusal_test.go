package hotels

import (
	"context"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/models"
)

// #834: the plural name search reports a Google refusal on its google_hotels
// row, whether the whole search failed or another provider answered.

func TestSearchHotelsByName_GoogleRefusalOnErrorPath(t *testing.T) {
	stubGooglePages(t, func(int, string) (parseResult, error) { return parseResult{}, errGoogleQuota })
	_, statuses, err := SearchHotelsByName(context.Background(), "Hotel Nowhere", "", "2027-08-10", "2027-08-12", "EUR")
	if err == nil {
		t.Fatal("want an error: no provider answered")
	}
	if row := googleRowOf(t, statuses); row.Status != models.StatusRateLimited {
		t.Fatalf("google_hotels row = %+v, want rate_limited", row)
	}
}

func TestSearchHotelsByName_GoogleRefusalBesideAnotherAnswer(t *testing.T) {
	stubGooglePages(t, func(int, string) (parseResult, error) { return parseResult{}, errGoogleQuota })
	orig := SearchBooking
	t.Cleanup(func() { SearchBooking = orig })
	SearchBooking = func(context.Context, string, HotelSearchOptions) ([]models.HotelResult, error) {
		return []models.HotelResult{{Name: "Hotel Nowhere", Price: 90, Currency: "EUR", BookingURL: "https://www.booking.com/hotel/x"}}, nil
	}
	_, statuses, _ := SearchHotelsByName(context.Background(), "Hotel Nowhere", "", "2027-08-10", "2027-08-12", "EUR")
	if row := googleRowOf(t, statuses); row.Status != models.StatusRateLimited {
		t.Fatalf("google_hotels row = %+v, want rate_limited", row)
	}
}
