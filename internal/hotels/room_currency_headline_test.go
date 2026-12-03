package hotels

import (
	"strings"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/models"
)

// fixedRates converts with fixed test rates: 1 USD = 0.9 EUR. Pairs it does
// not know fail, like a missing exchange rate.
func fixedRates(amount float64, from, to string) (float64, bool) {
	if strings.EqualFold(from, "USD") && strings.EqualFold(to, "EUR") {
		return amount * 0.9, true
	}
	return 0, false
}

// TestBestRoomSource_ComparesAcrossCurrencies pins #829: within one confidence
// tier the cheapest room after conversion leads, not the smallest raw number.
func TestBestRoomSource_ComparesAcrossCurrencies(t *testing.T) {
	rooms := []models.Room{
		{Name: "EUR room", NightlyPrice: 95, Currency: "EUR", Source: "google_hotels", PriceConfidence: models.PriceConfidenceVerified},
		// USD 100 is EUR 90 at the test rate: cheaper than EUR 95.
		{Name: "USD room", NightlyPrice: 100, Currency: "USD", Source: "booking.com", PriceConfidence: models.PriceConfidenceVerified},
	}
	src, ok := bestRoomSource(rooms, "EUR", fixedRates)
	if !ok || src.Currency != "USD" || src.Price != 100 {
		t.Fatalf("headline = %v %s (ok=%v), want USD 100 (EUR 90 after conversion)", src.Price, src.Currency, ok)
	}

	// Reverse the prices: USD 110 is EUR 99, dearer than EUR 95, though
	// 95 < 110 raw would agree; and USD 104 (EUR 93.6) must beat EUR 95
	// even though 104 > 95 raw.
	rooms[1].NightlyPrice = 110
	if src, _ := bestRoomSource(rooms, "EUR", fixedRates); src.Currency != "EUR" {
		t.Fatalf("headline = %v %s, want EUR 95", src.Price, src.Currency)
	}
	rooms[1].NightlyPrice = 104
	if src, _ := bestRoomSource(rooms, "EUR", fixedRates); src.Currency != "USD" {
		t.Fatalf("headline = %v %s, want USD 104 (EUR 93.60)", src.Price, src.Currency)
	}
}

// TestBestRoomSource_UnconvertibleRanksAfterRequestedCurrency: with no rate,
// a foreign-currency room cannot be compared, so it ranks after rooms in the
// requested currency in the same tier, whatever its raw amount.
func TestBestRoomSource_UnconvertibleRanksAfterRequestedCurrency(t *testing.T) {
	rooms := []models.Room{
		{Name: "GBP room", NightlyPrice: 50, Currency: "GBP", PriceConfidence: models.PriceConfidenceVerified},
		{Name: "EUR room", NightlyPrice: 95, Currency: "EUR", PriceConfidence: models.PriceConfidenceVerified},
	}
	if src, _ := bestRoomSource(rooms, "EUR", fixedRates); src.Currency != "EUR" {
		t.Fatalf("headline = %v %s, want EUR 95", src.Price, src.Currency)
	}
	// A higher tier still wins regardless of currency.
	rooms[0].PriceConfidence = models.PriceConfidenceVerified
	rooms[1].PriceConfidence = models.PriceConfidenceRoomLevel
	if src, _ := bestRoomSource(rooms, "EUR", fixedRates); src.Currency != "GBP" {
		t.Fatalf("headline = %v %s, want the verified GBP room", src.Price, src.Currency)
	}
}

// TestBestRoomSource_CandidatesCompareNightlyAmounts builds candidates the way
// enrichHotelRooms does (roomTypeToModelRoom plus quoteCandidate per seller
// quote) and pins that only per-night amounts compete: a seller quote with
// only a stay total, here 80 for two nights against a 95 nightly room, must
// not become the headline. Its total is not a nightly rate.
func TestBestRoomSource_CandidatesCompareNightlyAmounts(t *testing.T) {
	yes := true
	rt := RoomType{
		Name: "Double Room", Price: 95, NightlyPrice: 95, TotalPrice: 190, TaxesFeesIncluded: &yes,
		Currency: "EUR", Source: "google_hotels",
		InventoryOptions: []models.RoomInventoryQuote{{
			Provider: "Expedia", Source: "google_hotels", TotalPrice: 80, Currency: "EUR",
			PriceBasis: models.PriceBasisTaxInclusiveTotal, PriceConfidence: models.PriceConfidenceVerified,
		}},
	}
	candidates := []models.Room{roomTypeToModelRoom(rt)}
	for _, q := range rt.InventoryOptions {
		candidates = append(candidates, quoteCandidate(q))
	}
	src, ok := bestRoomSource(candidates, "EUR", fixedRates)
	if !ok || src.Price != 95 {
		t.Fatalf("headline = %v (ok=%v), want the 95 nightly room, not the 80 stay total", src.Price, ok)
	}
}

// TestBestRoomSource_IncomparableCurrenciesKeepFirst: two rooms in currencies
// with no rate to the requested one cannot be ordered, so the first in the
// existing order stays, never the smaller raw number.
func TestBestRoomSource_IncomparableCurrenciesKeepFirst(t *testing.T) {
	gbp := models.Room{Name: "GBP room", NightlyPrice: 80, Currency: "GBP", PriceConfidence: models.PriceConfidenceVerified}
	jpy := models.Room{Name: "JPY room", NightlyPrice: 9000, Currency: "JPY", PriceConfidence: models.PriceConfidenceVerified}
	if src, _ := bestRoomSource([]models.Room{jpy, gbp}, "EUR", fixedRates); src.Currency != "JPY" {
		t.Fatalf("headline = %v %s, want the first room (JPY)", src.Price, src.Currency)
	}
	if src, _ := bestRoomSource([]models.Room{gbp, jpy}, "EUR", fixedRates); src.Currency != "GBP" {
		t.Fatalf("headline = %v %s, want the first room (GBP)", src.Price, src.Currency)
	}
	// Same unconvertible currency still compares: GBP 70 beats GBP 80.
	cheaper := gbp
	cheaper.NightlyPrice = 70
	if src, _ := bestRoomSource([]models.Room{gbp, cheaper}, "EUR", fixedRates); src.Price != 70 {
		t.Fatalf("headline = %v %s, want GBP 70", src.Price, src.Currency)
	}
}
