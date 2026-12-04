package pricefeed

import (
	"testing"

	"github.com/MikkoParkkola/trvl/internal/models"
)

// A monthly rent is never a night's price: the cheapest-per-night pick skips
// it even when it is the only priced row or nominally the smallest (#802).
func TestCheapestHotel_SkipsMonthlyRent(t *testing.T) {
	rent := models.HotelResult{Name: "Flat", Price: 90, ComparablePrice: 90, Currency: "EUR", PriceBasis: models.PriceBasisMonthly}
	hotel := models.HotelResult{Name: "Hotel", Price: 120, ComparablePrice: 120, Currency: "EUR"}
	if got := CheapestHotel([]models.HotelResult{rent, hotel}); got.Name != "Hotel" {
		t.Fatalf("want the nightly hotel, got %+v", got)
	}
	if got := CheapestHotel([]models.HotelResult{rent}); got.Price != 0 {
		t.Fatalf("a list of only monthly rents has no cheapest night, got %+v", got)
	}
}
