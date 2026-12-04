package main

// `trvl forecast <route>` places a quoted price among the prices trvl has
// already seen for the same trip (MIK-3084, reworked in MIK-9358). The data
// is the watch store: cheapest fares logged by single-route searches, plus
// the best-covered one-way watch on the same flight. Wait odds were dropped
// because stored history cannot support them yet (MIK-10965).

import (
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/MikkoParkkola/trvl/internal/preferences"
	"github.com/MikkoParkkola/trvl/internal/watch"
	"github.com/spf13/cobra"
)

func forecastCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "forecast <route>",
		Short: "Where a quoted price sits among prices seen for the same trip",
		Long: `Compare a quoted price with the prices trvl has recorded for the same
route and travel date: lowest, median and highest seen, how far the quote
is from the median, and a low / typical / high verdict once at least 10
prices exist.

Prices are recorded when you search a single route (trvl flights, trvl
hotel prices) and when a price watch checks it. For flights, <route> is
ORIGIN-DEST as searched (e.g. AMS-VLC) and the quote is compared with the
one-way history; for hotels it is the hotel id.

The quote is read in your display currency unless --currency says
otherwise; only history in that currency is compared. Recorded prices can
be weeks old, and flight history saved by trvl 1.30.1 or older may include
round-trip fares.`,
		Args:    cobra.ExactArgs(1),
		Example: "  trvl forecast AMS-VLC --trip-date 2027-01-15 --price 140\n  trvl forecast <hotel-id> --kind hotel --trip-date 2027-01-15 --price 95 --currency USD --format json",
		RunE:    runForecast,
	}
	cmd.Flags().String("kind", "flight", "flight or hotel")
	cmd.Flags().Float64("price", 0, "Quoted price to place (required)")
	cmd.Flags().String("trip-date", "", "Departure or check-in date, YYYY-MM-DD (required)")
	cmd.Flags().String("currency", "", "Currency of --price (default: your display currency)")
	cmd.Flags().Int("horizon", 7, "")
	cmd.Flags().String("history-path", "", "")
	_ = cmd.Flags().MarkDeprecated("horizon", "ignored: wait odds were removed")
	_ = cmd.Flags().MarkDeprecated("history-path", "ignored: forecast reads the watch store in ~/.trvl")
	_ = cmd.MarkFlagRequired("price")
	_ = cmd.MarkFlagRequired("trip-date")
	return cmd
}

func runForecast(cmd *cobra.Command, args []string) error {
	route := strings.TrimSpace(args[0])
	kind, _ := cmd.Flags().GetString("kind")
	kind = strings.ToLower(strings.TrimSpace(kind))
	price, _ := cmd.Flags().GetFloat64("price")
	dateStr, _ := cmd.Flags().GetString("trip-date")
	currency, _ := cmd.Flags().GetString("currency")
	format, _ := cmd.Flags().GetString("format")

	if math.IsNaN(price) || math.IsInf(price, 0) || price <= 0 {
		return fmt.Errorf("forecast: --price must be a positive number")
	}
	tripDate, err := time.Parse("2006-01-02", dateStr)
	if err != nil {
		return fmt.Errorf("forecast: invalid trip-date %q: %w", dateStr, err)
	}
	if tripDate.Before(time.Now().UTC().Truncate(24 * time.Hour)) {
		return fmt.Errorf("forecast: trip-date %s has passed", dateStr)
	}

	var key string
	switch kind {
	case "flight":
		origin, dest, ok := splitForecastRoute(route)
		if !ok {
			return fmt.Errorf("forecast: flight route must be ORIGIN-DEST, got %q", route)
		}
		key = watch.RouteKey("flight", origin, dest, dateStr)
	case "hotel":
		if route == "" {
			return fmt.Errorf("forecast: hotel id must not be empty")
		}
		key = watch.RouteKey("hotel", route, "", dateStr)
	default:
		return fmt.Errorf("forecast: --kind must be flight or hotel, got %q", kind)
	}

	source := "flag"
	if currency = strings.ToUpper(strings.TrimSpace(currency)); currency == "" {
		source = "preference"
		currency = "EUR"
		if prefs, err := preferences.Load(); err == nil && strings.TrimSpace(prefs.DisplayCurrency) != "" {
			currency = strings.ToUpper(strings.TrimSpace(prefs.DisplayCurrency))
		}
	}
	if !watch.IsValidCurrencyFormat(currency) {
		return fmt.Errorf("forecast: invalid currency %q", currency)
	}

	store, err := watch.DefaultStore()
	if err != nil {
		return err
	}
	if err := store.Load(); err != nil {
		return fmt.Errorf("forecast: read price history: %w", err)
	}
	var watches []watch.Watch
	if kind == "flight" {
		watches = store.List()
	}
	v := buildForecastView(kind, route, dateStr, price, currency, source, store.RouteHistory(key), watches, store.History)

	out := cmd.OutOrStdout()
	if format == "json" {
		return json.NewEncoder(out).Encode(v)
	}
	renderForecastView(out, v)
	return nil
}

// splitForecastRoute reads "AMS-VLC" as the origin and destination that
// single-route searches log under.
func splitForecastRoute(route string) (string, string, bool) {
	origin, dest, ok := strings.Cut(route, "-")
	origin, dest = strings.TrimSpace(origin), strings.TrimSpace(dest)
	if !ok || origin == "" || dest == "" || strings.Contains(dest, "-") {
		return "", "", false
	}
	return origin, dest, true
}
