package hotels

import (
	"context"
	"testing"
	"time"

	"github.com/MikkoParkkola/trvl/internal/batchexec"
	"github.com/MikkoParkkola/trvl/internal/breaker"
	"github.com/MikkoParkkola/trvl/internal/models"
)

// Google's pages take most of a search, so the other sources must not wait
// for them: here Google answers only once another source has been asked.
func TestSearchHotels_AsksTheOtherSourcesWhileGoogleIsStillAnswering(t *testing.T) {
	origFetch, origBooking, origBreaker := fetchHotelPageFullFn, SearchBooking, hotelBreaker
	t.Cleanup(func() {
		fetchHotelPageFullFn, SearchBooking, hotelBreaker = origFetch, origBooking, origBreaker
	})
	hotelBreaker = breaker.NewWithConfig(1, time.Minute)

	asked := make(chan struct{})
	SearchBooking = func(context.Context, string, HotelSearchOptions) ([]models.HotelResult, error) {
		close(asked)
		return []models.HotelResult{{Name: "Harbour House", Price: 90, Currency: "EUR"}}, nil
	}
	inTime := false
	fetchHotelPageFullFn = func(context.Context, *batchexec.Client, string, HotelSearchOptions, int, string) (parseResult, error) {
		select {
		case <-asked:
			inTime = true
		case <-time.After(5 * time.Second):
		}
		return parseResult{Hotels: []models.HotelResult{{Name: "Old Mill Hotel", Price: 120, Currency: "EUR"}}}, nil
	}

	result, err := SearchHotels(context.Background(), "Ischia asked together", HotelSearchOptions{
		CheckIn: "2026-09-03", CheckOut: "2026-09-08", Currency: "EUR", MaxPages: 1,
		CenterLat: 40.73, CenterLon: 13.96, Providers: []string{"google_hotels", "booking"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !inTime {
		t.Error("Booking.com was asked only after Google had answered")
	}
	if len(result.Hotels) != 2 {
		t.Errorf("got %d hotels, want one from each source", len(result.Hotels))
	}
}
