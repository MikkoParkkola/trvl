package hotels

import (
	"testing"

	"github.com/MikkoParkkola/trvl/internal/models"
)

// TestBestRoomSource_OrderAndEdgeCases pins the pairwise rules in both input
// orders, plus currency-code case, a missing currency, a bad rate, and no
// requested currency at all.
func TestBestRoomSource_OrderAndEdgeCases(t *testing.T) {
	v := models.PriceConfidenceVerified
	usd := models.Room{Name: "usd", NightlyPrice: 100, Currency: "usd", PriceConfidence: v} // EUR 90, lowercase code
	gbp := models.Room{Name: "gbp", NightlyPrice: 50, Currency: "GBP", PriceConfidence: v}  // no rate
	eur := models.Room{Name: "eur", NightlyPrice: 95, Currency: "EUR", PriceConfidence: v}
	blank := models.Room{Name: "blank", NightlyPrice: 10, PriceConfidence: v} // no currency given
	eur2 := models.Room{Name: "eur2", NightlyPrice: 99, Currency: "EUR", PriceConfidence: v}

	pick := func(t *testing.T, target string, conv func(float64, string, string) (float64, bool), rooms ...models.Room) string {
		t.Helper()
		src, ok := bestRoomSource(rooms, target, conv)
		if !ok {
			t.Fatal("no headline")
		}
		for _, r := range rooms {
			if r.NightlyPrice == src.Price && r.Currency == src.Currency {
				return r.Name
			}
		}
		return "?"
	}
	for _, tc := range []struct {
		name  string
		rooms []models.Room
		want  string
	}{
		{"converted beats unconvertible", []models.Room{usd, gbp}, "usd"},
		{"converted beats unconvertible, reversed", []models.Room{gbp, usd}, "usd"},
		{"converted beats dearer requested", []models.Room{eur, usd}, "usd"},
		// The incumbent's comparable price (EUR 90) differs from its raw one
		// (100): EUR 92 falls between and must not displace it.
		{"converted incumbent keeps against a price between", []models.Room{usd, {Name: "eur92", NightlyPrice: 92, Currency: "EUR", PriceConfidence: v}}, "usd"},
		{"missing currency ranks after requested", []models.Room{blank, eur}, "eur"},
		{"missing currency ranks after requested, reversed", []models.Room{eur, blank}, "eur"},
		{"dearer same currency second", []models.Room{eur, eur2}, "eur"},
		{"dearer same currency first", []models.Room{eur2, eur}, "eur"},
		{"two missing currencies keep the first", []models.Room{blank, {Name: "blank2", NightlyPrice: 5, PriceConfidence: v}}, "blank"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := pick(t, "EUR", fixedRates, tc.rooms...); got != tc.want {
				t.Fatalf("headline = %s, want %s", got, tc.want)
			}
		})
	}

	t.Run("bad rate is a failed conversion", func(t *testing.T) {
		zero := func(float64, string, string) (float64, bool) { return 0, true }
		if got := pick(t, "EUR", zero, usd, eur); got != "eur" {
			t.Fatalf("headline = %s, want eur (a zero rate must not make usd free)", got)
		}
	})
	t.Run("no requested currency compares only like with like", func(t *testing.T) {
		if got := pick(t, "", nil, gbp, eur); got != "gbp" {
			t.Fatalf("headline = %s, want the first (gbp)", got)
		}
		if got := pick(t, "", nil, eur, gbp); got != "eur" {
			t.Fatalf("headline = %s, want the first (eur)", got)
		}
		if got := pick(t, "", nil, eur2, eur); got != "eur" {
			t.Fatalf("headline = %s, want eur (same currency still compares)", got)
		}
	})
}

// TestQuoteCandidate_TotalOnlyCannotHeadline pins the price-basis invariant at
// the builder: a seller quote with only a stay total yields no headline price.
func TestQuoteCandidate_TotalOnlyCannotHeadline(t *testing.T) {
	q := models.RoomInventoryQuote{TotalPrice: 80, Currency: "EUR", PriceConfidence: models.PriceConfidenceVerified}
	if p := roomHeadlinePrice(quoteCandidate(q)); p != 0 {
		t.Fatalf("total-only quote headline price = %v, want 0", p)
	}
	if quoteCanHeadline(q) {
		t.Fatal("a total-only quote must not be able to headline")
	}
}
