package destinations

import (
	"context"
	"testing"
	"time"

	"github.com/MikkoParkkola/trvl/internal/credits"
)

func TestNearbyCreditsNameOnlyTheSourcesUsed(t *testing.T) {
	t.Parallel()
	cases := []struct {
		osm, geoapify bool
		want          string
	}{
		{false, false, ""},
		{true, false, credits.Lines(credits.OpenStreetMap)},
		{true, true, credits.Lines(credits.OpenStreetMap, credits.Geoapify)},
		{false, true, credits.Lines(credits.OpenStreetMap, credits.Geoapify)},
	}
	for _, c := range cases {
		if got := nearbyCredits(c.osm, c.geoapify); got != c.want {
			t.Errorf("osm=%v geoapify=%v: %q, want %q", c.osm, c.geoapify, got, c.want)
		}
	}
}

func TestWikivoyageGuideCarriesItsCredit(t *testing.T) {
	t.Parallel()
	g := parseWikivoyageExtract("Oslo", "Intro line\n== See ==\nA museum")
	if g.Attribution != credits.Line(credits.Wikivoyage) || g.Attribution == "" {
		t.Fatalf("Attribution = %q", g.Attribution)
	}
}

func TestFetchCurrencyCreditsOnlyAShownRate(t *testing.T) {
	currencyCache.Lock()
	currencyCache.rates = map[string]float64{"EUR": 1, "USD": 1.1}
	currencyCache.fetched = time.Now()
	currencyCache.Unlock()

	known, err := FetchCurrency(context.Background(), "USD")
	if err != nil || known.ExchangeRate == 0 || known.Attribution != credits.Line(credits.ExchangeRates) {
		t.Fatalf("known rate: %+v %v", known, err)
	}
	unknown, _ := FetchCurrency(context.Background(), "ZZZ")
	if unknown.ExchangeRate != 0 || unknown.Attribution != "" {
		t.Fatalf("no rate shown must mean no credit: %+v", unknown)
	}
}

func TestConvertCurrencyMarksTheRateCreditOnlyWhenARateWasUsed(t *testing.T) {
	currencyCache.Lock()
	currencyCache.rates = map[string]float64{"EUR": 1, "USD": 1.1}
	currencyCache.fetched = time.Now()
	currencyCache.Unlock()

	ctx, c := credits.WithCollector(context.Background())
	if got, cur := ConvertCurrency(ctx, 10, "EUR", "ZZZ"); cur != "EUR" || got != 10 || c.Line() != "" {
		t.Fatalf("an unknown target must return the amount unchanged and unmarked: %v %q %q", got, cur, c.Line())
	}
	if _, cur := ConvertCurrency(ctx, 10, "EUR", "EUR"); cur != "EUR" || c.Line() != "" {
		t.Fatalf("same currency uses no rate: %q %q", cur, c.Line())
	}
	if got, cur := ConvertCurrency(ctx, 10, "EUR", "USD"); cur != "USD" || got != 11 {
		t.Fatalf("conversion: %v %q", got, cur)
	}
	if c.Line() != credits.Line(credits.ExchangeRates) {
		t.Fatalf("credit = %q", c.Line())
	}
}
