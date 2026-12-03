package hotels

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/batchexec"
	"github.com/MikkoParkkola/trvl/internal/models"
)

// #834: when the price RPC has no partner prices and the search-page
// fallback is refused by Google, `trvl prices` must report the refusal, not
// "the price service returned no data".

func priceFallbackWorld(t *testing.T, page func(loc string) (parseResult, error)) {
	t.Helper()
	noSerpAPIKey(t)
	for _, q := range []string{"Vienna", "Wien", "Hotel Sacher Vienna", "Hotel Sacher, Vienna"} {
		seedGeoAt(t, q, viennaLat, viennaLon)
	}
	body, err := os.ReadFile("testdata/price_empty_payload.txt")
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	useTestDefaultClient(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write(body)
	}))
	orig := fetchHotelPageFullFn
	t.Cleanup(func() { fetchHotelPageFullFn = orig })
	fetchHotelPageFullFn = func(_ context.Context, _ *batchexec.Client, loc string, _ HotelSearchOptions, _ int, _ string) (parseResult, error) {
		return page(loc)
	}
}

func TestGetHotelPrices_RefusedSearchFallbackIsRateLimited(t *testing.T) {
	priceFallbackWorld(t, func(string) (parseResult, error) { return parseResult{}, errGoogleQuota })
	opts := priceOpts()
	opts.Location = "Hotel Sacher, Vienna"

	_, err := GetHotelPricesWithOpts(context.Background(), opts)
	if errors.Is(err, ErrPriceNoData) {
		t.Fatalf("err = %v: a refusal reported as no data", err)
	}
	requireRateLimited(t, "refused search fallback", err)
}

// The cooldown-bearing refusal is the one reported, even when a later
// candidate meets only a plain refusal.
func TestGetHotelPrices_FallbackKeepsTheStrongestRefusal(t *testing.T) {
	n := 0
	priceFallbackWorld(t, func(string) (parseResult, error) {
		n++
		if n == 1 {
			return parseResult{}, errGoogleQuota
		}
		return parseResult{}, fmt.Errorf("google hotel search: %w", batchexec.ErrBlocked)
	})
	opts := priceOpts()
	opts.Location = "Hotel Sacher, Vienna"

	_, err := GetHotelPricesWithOpts(context.Background(), opts)
	if n < 2 {
		t.Fatalf("precondition: %d candidate searches ran, want the refusal and a later block", n)
	}
	if !errors.Is(err, batchexec.ErrRefused) {
		t.Fatalf("err = %v, want the cooldown refusal kept over a later plain block", err)
	}
}

// A candidate that yields the hotel's price still wins over an earlier
// refusal.
func TestGetHotelPrices_FallbackPriceWinsOverRefusal(t *testing.T) {
	refused := false
	priceFallbackWorld(t, func(loc string) (parseResult, error) {
		if loc == "Vienna" || loc == "Wien" {
			refused = true
			return parseResult{}, errGoogleQuota
		}
		return parseResult{Hotels: []models.HotelResult{{Name: "Hotel Sacher Wien", HotelID: "/g/11b6d4_v_4", Price: 410, Currency: "EUR"}}}, nil
	})
	opts := priceOpts()
	opts.Location = "Hotel Sacher, Vienna"

	res, err := GetHotelPricesWithOpts(context.Background(), opts)
	if !refused {
		t.Fatal("precondition: the refused city candidate never ran")
	}
	if err != nil || res == nil || len(res.Providers) == 0 || res.Providers[0].Price != 410 {
		t.Fatalf("res = %+v, err = %v; want the 410 EUR fallback price", res, err)
	}
}
