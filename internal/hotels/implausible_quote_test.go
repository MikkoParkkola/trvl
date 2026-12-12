package hotels

import (
	"context"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/models"
)

// MIK-11348 round 2: the plausibility rule applies to each provider quote, not
// only the headline, so a data-error quote cannot sit in a kept hotel's
// sources or inflate its savings.

func quote(provider string, price float64) models.PriceSource {
	return models.PriceSource{Provider: provider, Price: price, Currency: "EUR", PriceBasis: models.PriceBasisRoomNightly}
}

func TestImplausibleNightlyPrice(t *testing.T) {
	for _, c := range []struct {
		price    float64
		currency string
		want     bool
	}{
		{61, "EUR", false},
		{100000, "EUR", false},
		{100001, "EUR", true},
		{17033665, "eur", true},
		{-1, "EUR", true},
		{-1, "JPY", true},
		{2_000_000, "JPY", false},
		{0, "EUR", false},
	} {
		if got := ImplausibleNightlyPrice(c.price, c.currency); got != c.want {
			t.Errorf("ImplausibleNightlyPrice(%v, %q) = %v, want %v", c.price, c.currency, got, c.want)
		}
	}
}

func TestDropImplausibleQuotes_KeepsHotelWithValidQuote(t *testing.T) {
	h := models.HotelResult{Name: "Mixed", HotelID: "m", Price: 17033665, Currency: "EUR",
		Sources: []models.PriceSource{quote("agoda", 17033665), quote("booking", 84)}}
	kept, dropped := dropImplausibleQuotes([]models.HotelResult{h})
	if dropped != 0 || len(kept) != 1 {
		t.Fatalf("dropped = %d, kept = %d, want the hotel kept", dropped, len(kept))
	}
	if len(kept[0].Sources) != 1 || kept[0].Sources[0].Provider != "booking" {
		t.Fatalf("sources = %+v, want only the booking quote", kept[0].Sources)
	}
}

func TestDropImplausibleQuotes_NoUsableQuoteDropsHotel(t *testing.T) {
	h := models.HotelResult{Name: "Bad", HotelID: "b", Price: 17033665, Currency: "EUR",
		Sources: []models.PriceSource{quote("agoda", 17033665), quote("booking", 20000000)}}
	ok := models.HotelResult{Name: "Fine", HotelID: "f", Price: 70, Currency: "EUR", Sources: []models.PriceSource{quote("agoda", 70)}}
	kept, dropped := dropImplausibleQuotes([]models.HotelResult{h, ok})
	if dropped != 1 || len(kept) != 1 || kept[0].Name != "Fine" {
		t.Fatalf("dropped = %d, kept = %v", dropped, rowNames(kept))
	}
}

// A monthly quote is judged per night, like a monthly row.
func TestDropImplausibleQuotes_MonthlyQuotePerNight(t *testing.T) {
	m := models.PriceSource{Provider: "wunderflats", Price: 150000, Currency: "EUR", PriceBasis: models.PriceBasisMonthly}
	bad := models.PriceSource{Provider: "spotahome", Price: 17033665, Currency: "EUR", PriceBasis: models.PriceBasisMonthly}
	h := models.HotelResult{Name: "Flat", HotelID: "x", Price: 150000, Currency: "EUR", PriceBasis: models.PriceBasisMonthly, Sources: []models.PriceSource{m, bad}}
	kept, dropped := dropImplausibleQuotes([]models.HotelResult{h})
	if dropped != 0 || len(kept) != 1 || len(kept[0].Sources) != 1 || kept[0].Sources[0].Provider != "wunderflats" {
		t.Fatalf("dropped = %d, kept = %+v", dropped, kept)
	}
}

// Through the whole search: the kept hotel's quotes and savings carry no data
// error, and the hotel is not counted as omitted.
func TestSearchKeepsHotelWhenOneQuoteIsImplausible(t *testing.T) {
	stubGoogleHotels(t, []models.HotelResult{{
		Name: "Hotel Mixed", HotelID: "/g/mixed", Price: 90, Currency: "EUR", Lat: 41.39, Lon: 2.17,
		Sources: []models.PriceSource{quote("google_hotels", 90), quote("agoda", 17033665)},
	}})
	freshHotelBreaker(t)
	opts := HotelSearchOptions{CheckIn: "2027-02-12", CheckOut: "2027-02-15", Currency: "EUR", MaxPages: 1}
	opts.CenterLat, opts.CenterLon = 41.3874, 2.1686
	res, err := SearchHotelsWithClient(context.Background(), offlineSearchClient(t), "Barcelona", opts)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Hotels) != 1 || res.ImplausibleOmitted != 0 {
		t.Fatalf("hotels = %v, omitted = %d, want the hotel kept and not counted", rowNames(res.Hotels), res.ImplausibleOmitted)
	}
	h := res.Hotels[0]
	for _, s := range h.Sources {
		if ImplausibleNightlyPrice(s.Price, s.Currency) {
			t.Errorf("source %s kept an implausible quote %v", s.Provider, s.Price)
		}
	}
	if h.Savings > MaxPlausibleNightlyPrice {
		t.Errorf("savings = %v, inflated by an implausible quote", h.Savings)
	}
	if h.Price != 90 {
		t.Errorf("headline = %v, want 90", h.Price)
	}
}
