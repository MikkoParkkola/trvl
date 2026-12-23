package ground

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/MikkoParkkola/trvl/internal/models"
	"golang.org/x/time/rate"
)

// withFlixBusSearchAnswer serves price as the one available result of every
// FlixBus route search, and an empty list to every autocomplete call.
func withFlixBusSearchAnswer(t *testing.T, price string) {
	t.Helper()
	body := `{"trips":[{"departure_city_id":"c1","arrival_city_id":"c2","results":{"r1":{` +
		`"uid":"r1","status":"available","price":` + price + `,` +
		`"departure":{"date":"2027-01-15T08:00:00+05:30","city_id":"c1","station_id":"s1"},` +
		`"arrival":{"date":"2027-01-15T13:00:00+05:30","city_id":"c2","station_id":"s2"},` +
		`"duration":{"hours":5,"minutes":0},"legs":[]}}}]}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if strings.Contains(r.URL.Path, "/search/service/") {
			_, _ = w.Write([]byte(body))
			return
		}
		_, _ = w.Write([]byte(`[]`))
	}))
	origClient, origLimiter := httpClient, flixbusLimiter
	httpClient = &http.Client{Transport: &urlRewriter{base: srv.URL}, Timeout: 5 * time.Second}
	flixbusLimiter = rate.NewLimiter(rate.Inf, 1)
	t.Cleanup(func() { srv.Close(); httpClient, flixbusLimiter = origClient, origLimiter })
}

// TestSearchFlixBusPriceIncludesServiceFee pins that a FlixBus price is what
// one online booking costs: FlixBus adds a service fee per booking and sends
// the sum as total_with_platform_fee. Values are INVENTED, in the shape of
// FlixBus answers saved for MIK-11555.
func TestSearchFlixBusPriceIncludesServiceFee(t *testing.T) {
	for _, c := range []struct {
		name, price string
		want        float64
		provenance  models.PriceProvenance
	}{
		{"fee included", `{"total":4.49,"original":4.49,"total_with_platform_fee":5.88}`, 5.88, models.PriceLive},
		{"local currency", `{"total":209,"original":209,"total_with_platform_fee":219}`, 219, models.PriceLive},
		{"no fee field", `{"total":9.99,"original":9.99}`, 9.99, models.PriceLive},
		{"fee total not larger", `{"total":9.99,"total_with_platform_fee":9.99}`, 9.99, models.PriceLive},
		{"zero total stays unpriced", `{"total":0,"total_with_platform_fee":1.39}`, 0, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			withFlixBusSearchAnswer(t, c.price)
			routes, err := SearchFlixBus(context.Background(), "c1", "c2", "2027-01-15", SearchOptions{Currency: "EUR"})
			if err != nil || len(routes) != 1 {
				t.Fatalf("SearchFlixBus: %d routes, err %v", len(routes), err)
			}
			if routes[0].Price != c.want || routes[0].PriceProvenance != c.provenance {
				t.Errorf("price %v (%q), want %v (%q)", routes[0].Price, routes[0].PriceProvenance, c.want, c.provenance)
			}
		})
	}
}

// TestFlixBusBudgetCountsTheServiceFee pins that the local budget check sees
// the price with the fee: a 4.49 fare that costs 5.88 to book is over a 5.00
// budget and inside a 5.88 one. INVENTED values.
func TestFlixBusBudgetCountsTheServiceFee(t *testing.T) {
	same := func(_ context.Context, amount float64, _, _ string) (float64, bool) { return amount, true }
	for _, c := range []struct {
		budget float64
		kept   int
	}{{5.00, 0}, {5.87, 0}, {5.88, 1}} {
		withFlixBusSearchAnswer(t, `{"total":4.49,"original":4.49,"total_with_platform_fee":5.88}`)
		opts := SearchOptions{Currency: "EUR", MaxPrice: c.budget}
		routes, err := SearchFlixBus(context.Background(), "c1", "c2", "2027-01-15", opts)
		if err != nil {
			t.Fatalf("SearchFlixBus: %v", err)
		}
		normalizeGroundCurrencies(context.Background(), routes, "EUR", same)
		if got := len(filterGroundRoutes(routes, opts)); got != c.kept {
			t.Errorf("budget %.2f kept %d routes, want %d", c.budget, got, c.kept)
		}
	}
}
