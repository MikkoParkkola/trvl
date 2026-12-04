package ground

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/MikkoParkkola/trvl/internal/models"
)

func TestBrowserScrape_StationMissIsNotApplicable(t *testing.T) {
	ctx := context.Background()
	const d = "2026-07-15"
	cases := []struct {
		name, missing string // missing: the city the error must name
		call          func() error
	}{
		{"trainline from", "Narnia", func() error { _, err := browserScrapeTrainline(ctx, "Narnia", "Paris", d, "EUR"); return err }},
		{"trainline to", "Atlantis", func() error { _, err := browserScrapeTrainline(ctx, "Paris", "Atlantis", d, "EUR"); return err }},
	}
	for _, c := range cases {
		err := c.call()
		if !errors.Is(err, models.ErrNotApplicable) {
			t.Errorf("%s: err = %v, want it to wrap models.ErrNotApplicable", c.name, err)
		}
		if err == nil || !strings.Contains(err.Error(), c.missing) {
			t.Errorf("%s: err = %v, want it to name %q", c.name, err, c.missing)
		}
	}
}

func TestParseBrowserPrice(t *testing.T) {
	t.Parallel()

	cases := []struct {
		raw      string
		fallback string
		price    float64
		currency string
		ok       bool
	}{
		{raw: "£ 39.50", fallback: "EUR", price: 39.50, currency: "GBP", ok: true},
		{raw: "€12,30", fallback: "USD", price: 12.30, currency: "EUR", ok: true},
		{raw: "$99", fallback: "EUR", price: 99, currency: "USD", ok: true},
		{raw: "", fallback: "EUR", ok: false},
		{raw: "€ nope", fallback: "EUR", ok: false},
	}

	for _, tc := range cases {
		tc := tc
		t.Run(tc.raw, func(t *testing.T) {
			t.Parallel()
			price, currency, ok := parseBrowserPrice(tc.raw, tc.fallback)
			if ok != tc.ok {
				t.Fatalf("ok = %v, want %v", ok, tc.ok)
			}
			if !ok {
				return
			}
			if price != tc.price {
				t.Fatalf("price = %v, want %v", price, tc.price)
			}
			if currency != tc.currency {
				t.Fatalf("currency = %q, want %q", currency, tc.currency)
			}
		})
	}
}

func TestParseTrainlineBrowserText(t *testing.T) {
	t.Parallel()

	text := `
	06:31 09:47 £ 79.90
	08:01 11:18 £ 39.00
	09:31 12:47 £ 49.00
	`
	routes := parseTrainlineBrowserText(text, "London", "Paris", "2026-04-10", "EUR")
	if len(routes) != 3 {
		t.Fatalf("routes = %d, want 3", len(routes))
	}
	for _, route := range routes {
		if route.Provider != "trainline" {
			t.Fatalf("provider = %q, want trainline", route.Provider)
		}
		if route.Price != 39 {
			t.Fatalf("price = %v, want 39", route.Price)
		}
		if route.Currency != "GBP" {
			t.Fatalf("currency = %q, want GBP", route.Currency)
		}
		if route.Departure.City != "London" || route.Arrival.City != "Paris" {
			t.Fatalf("cities not populated: %+v", route)
		}
		if !strings.Contains(route.BookingURL, "/london/paris/2026-04-10") {
			t.Fatalf("booking URL = %q", route.BookingURL)
		}
	}
}

func TestParseTrainlineBrowserText_DailyMinimum(t *testing.T) {
	t.Parallel()

	routes := parseTrainlineBrowserText("Lowest fare today € 12.30", "Lyon", "Paris", "2026-04-10", "EUR")
	if len(routes) != 1 {
		t.Fatalf("routes = %d, want 1", len(routes))
	}
	if routes[0].Departure.Time != "2026-04-10" || routes[0].Arrival.Time != "2026-04-10" {
		t.Fatalf("daily-minimum times not preserved: %+v", routes[0])
	}
	if routes[0].Price != 12.30 || routes[0].Currency != "EUR" {
		t.Fatalf("price = %v %s, want 12.30 EUR", routes[0].Price, routes[0].Currency)
	}
}

func TestBrowserScrapeRoutes_UnsupportedProvider(t *testing.T) {
	t.Parallel()

	_, err := BrowserScrapeRoutes(context.Background(), "nosuchprovider", "London", "Paris", "2026-04-10", "EUR")
	if !errors.Is(err, errBrowserScraperUnsupportedProvider) {
		t.Fatalf("err = %v, want unsupported-provider error", err)
	}
}

func TestBrowserScrapeRoutes_TrainlineUsesGoBrowserSeam(t *testing.T) {
	orig := browserScraperNavigateText
	t.Cleanup(func() { browserScraperNavigateText = orig })

	var gotURL string
	browserScraperNavigateText = func(_ context.Context, targetURL string, dwell time.Duration) (string, error) {
		gotURL = targetURL
		if dwell != 15*time.Second {
			t.Fatalf("dwell = %v, want 15s", dwell)
		}
		return "06:31 09:47 £39", nil
	}

	routes, err := BrowserScrapeRoutes(context.Background(), "trainline", "London", "Paris", "2026-04-10", "EUR")
	if err != nil {
		t.Fatalf("BrowserScrapeRoutes: %v", err)
	}
	if len(routes) != 1 {
		t.Fatalf("routes = %d, want 1", len(routes))
	}
	if !strings.Contains(gotURL, "thetrainline.com/book/results") {
		t.Fatalf("target URL = %q", gotURL)
	}
}

func TestBrowserScrapeRoutes_Integration(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping browser integration test in short mode")
	}
	if testingEnv := strings.TrimSpace(os.Getenv("TRVL_TEST_BROWSER")); testingEnv == "" {
		t.Skip("set TRVL_TEST_BROWSER=1 to run browser integration tests")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	date := time.Now().AddDate(0, 1, 0).Format("2006-01-02")
	routes, err := BrowserScrapeRoutes(ctx, "trainline", "London", "Paris", date, "EUR")
	if err != nil {
		t.Skipf("browser scraper unavailable: %v", err)
	}
	if len(routes) == 0 {
		t.Skip("no routes returned")
	}
	if routes[0].Price <= 0 {
		t.Fatalf("price = %f, want > 0", routes[0].Price)
	}
}
