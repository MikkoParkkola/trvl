package providers

import (
	"encoding/json"
	"math"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/models"
)

// Shapes captured live from Airbnb's Berlin search page on 2026-12-04: a
// 2-night stay prices as a stay total, a 30-night stay as a monthly rate.
const airbnbTotalShape = `{"structuredDisplayPrice":{"primaryLine":{"orderedComponents":[
 {"discountedPrice":"€119"},{"qualifier":"total"}]},"displayPriceStyle":"REGULATED_TOTAL"}}`

const airbnbMonthlyShape = `{"structuredDisplayPrice":{"primaryLine":{"price":"€1,176",
 "qualifier":"monthly"},"displayPriceStyle":"MONTHLY"}}`

func airbnbItem(t *testing.T, raw string) any {
	t.Helper()
	var v any
	if err := json.Unmarshal([]byte(raw), &v); err != nil {
		t.Fatal(err)
	}
	return v
}

func TestAirbnbStayTotalBecomesNightly(t *testing.T) {
	var h models.HotelResult
	normalizeAirbnbListing(airbnbItem(t, airbnbTotalShape), &h, 2)
	if h.Price != 59.5 || h.Currency != "EUR" {
		t.Fatalf("2-night total €119: got %v %s, want 59.5 EUR", h.Price, h.Currency)
	}
}

func TestAirbnbMonthlyRateBecomesNightly(t *testing.T) {
	var h models.HotelResult
	normalizeAirbnbListing(airbnbItem(t, airbnbMonthlyShape), &h, 30)
	want := 1176.0 * 12 / 365
	if math.Abs(h.Price-want) > 0.01 {
		t.Fatalf("monthly €1,176 over 30 nights: got %v, want %.2f per night", h.Price, want)
	}
}
