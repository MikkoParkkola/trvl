package hotels

import (
	"context"
	"strings"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/models"
)

// MIK-11348: a hotel list must not show a price that is a data error (the
// Barcelona capture ranked a 17,033,665 EUR row first). The ceiling targets
// data errors, not luxury: real suites above 10,000 EUR a night exist.

func priced(name string, price float64) models.HotelResult {
	return models.HotelResult{Name: name, HotelID: name, Price: price, Currency: "EUR"}
}

func rowNames(in []models.HotelResult) []string {
	var out []string
	for _, h := range in {
		out = append(out, h.Name)
	}
	return out
}

func TestDropImplausiblePrices_Boundary(t *testing.T) {
	in := []models.HotelResult{
		priced("casa-gracia", 61),
		priced("suite", 12000), // real luxury suites above 10,000 stay
		priced("at-ceiling", 100000),
		priced("over-ceiling", 100001),
		priced("negative", -5),
		priced("unpriced", 0), // zero means unpriced and is shown as such
	}
	kept, dropped := dropImplausiblePrices(in)
	if dropped != 2 {
		t.Fatalf("dropped = %d, want 2 (over-ceiling and negative)", dropped)
	}
	if got := strings.Join(rowNames(kept), ","); got != "casa-gracia,suite,at-ceiling,unpriced" {
		t.Fatalf("kept = %s", got)
	}
	if MaxPlausibleNightlyPrice != 100000 {
		t.Fatalf("ceiling = %d, want 100000", MaxPlausibleNightlyPrice)
	}
}

// A row in another currency has no EUR-equivalent here: 2,000,000 yen is about
// 12,000 EUR, a real price, so the ceiling must not read it as euros. A
// negative price is wrong in any currency.
func TestDropImplausiblePrices_OtherCurrencySkipsCeiling(t *testing.T) {
	yen := priced("tokyo-hotel", 2_000_000)
	yen.Currency = "JPY"
	neg := priced("tokyo-negative", -100)
	neg.Currency = "JPY"
	kept, dropped := dropImplausiblePrices([]models.HotelResult{yen, neg})
	if dropped != 1 || len(kept) != 1 || kept[0].Name != "tokyo-hotel" {
		t.Fatalf("dropped = %d, kept = %v", dropped, rowNames(kept))
	}
}

// A monthly rent is judged by its per-night figure, not as a night's price; the
// sign check stays on the raw rent.
func TestDropImplausiblePrices_MonthlyUsesPerNightKey(t *testing.T) {
	big := monthlyRow("wunderflats", 150000) // a month's rent, plausible per night
	big.PerNightKey = 150000 * 12 / 365.0
	absurd := monthlyRow("spotahome", 17033665)
	absurd.HotelID = "absurd"
	absurd.PerNightKey = 17033665 * 12 / 365.0
	neg := monthlyRow("uniplaces", -900)
	neg.HotelID = "neg"
	neg.PerNightKey = 0
	kept, dropped := dropImplausiblePrices([]models.HotelResult{big, absurd, neg})
	if dropped != 2 || len(kept) != 1 || kept[0].HotelID != "wunderflats" {
		t.Fatalf("dropped = %d, kept = %v", dropped, rowNames(kept))
	}
}

// The three spotahome rows from the Barcelona capture, ahead of a real hotel.
func TestBarcelonaCaptureRows(t *testing.T) {
	rows := []models.HotelResult{
		monthlyRow("spotahome", 1550),
		monthlyRow("spotahome", 1950),
		monthlyRow("spotahome", 17033665),
		priced("Casa Gràcia", 61),
	}
	for i := range rows[:3] {
		rows[i].HotelID = []string{"a", "b", "c"}[i]
	}

	// Three nights: the rentals are left out as monthly, only the hotel stays.
	opts := stayOpts(StayAuto, "2027-02-12", "2027-02-15")
	kept, monthly := applyStayTerm(rows, opts)
	annotateMonthlyRows(kept, opts)
	kept, dropped := dropImplausiblePrices(kept)
	if monthly != 3 || dropped != 0 || len(kept) != 1 || kept[0].Name != "Casa Gràcia" {
		t.Fatalf("short stay: monthly=%d dropped=%d kept=%v", monthly, dropped, rowNames(kept))
	}

	// A month-long stay lists the rentals, but the 17M rent is a data error.
	opts = stayOpts(StayAuto, "2027-02-12", "2027-03-14")
	kept, monthly = applyStayTerm(rows, opts)
	annotateMonthlyRows(kept, opts)
	kept, dropped = dropImplausiblePrices(kept)
	if monthly != 0 || dropped != 1 || len(kept) != 3 {
		t.Fatalf("long stay: monthly=%d dropped=%d kept=%v", monthly, dropped, rowNames(kept))
	}
	for _, h := range kept {
		if h.Price > MaxPlausibleNightlyPrice {
			t.Fatalf("implausible row kept: %v", h.Price)
		}
	}
}

// Through the whole search: the absurd row is gone and the count is on the
// result.
func TestSearchDropsImplausiblePriceAndCountsIt(t *testing.T) {
	stubGoogleHotels(t, []models.HotelResult{
		{Name: "Hotel Fine", HotelID: "/g/fine", Price: 90, Currency: "EUR", Lat: 41.39, Lon: 2.17},
		{Name: "Hotel Absurd", HotelID: "/g/absurd", Price: 17033665, Currency: "EUR", Lat: 41.4, Lon: 2.17},
	})
	freshHotelBreaker(t)
	opts := HotelSearchOptions{CheckIn: "2027-02-12", CheckOut: "2027-02-15", Currency: "EUR", MaxPages: 1}
	opts.CenterLat, opts.CenterLon = 41.3874, 2.1686
	res, err := SearchHotelsWithClient(context.Background(), offlineSearchClient(t), "Barcelona", opts)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(sortedHotelNames(res.Hotels), ","); got != "Hotel Fine" {
		t.Fatalf("hotels = %s, want only Hotel Fine", got)
	}
	if res.ImplausibleOmitted != 1 {
		t.Fatalf("ImplausibleOmitted = %d, want 1", res.ImplausibleOmitted)
	}
}

func TestImplausibleOmittedNote(t *testing.T) {
	if ImplausibleOmittedNote(0) != "" {
		t.Fatal("no note when nothing was dropped")
	}
	one := ImplausibleOmittedNote(1)
	two := ImplausibleOmittedNote(2)
	if !strings.Contains(one, "Left out 1 hotel") || !strings.Contains(two, "Left out 2 hotels") {
		t.Fatalf("note counts wrong: %q / %q", one, two)
	}
	if !strings.Contains(one, "price") {
		t.Fatalf("note must say why: %q", one)
	}
}
