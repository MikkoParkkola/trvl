package main

import (
	"fmt"
	"io"
	"math"
	"sort"
	"strings"
	"time"

	"github.com/MikkoParkkola/trvl/internal/forecast"
	"github.com/MikkoParkkola/trvl/internal/pricesignal"
	"github.com/MikkoParkkola/trvl/internal/watch"
)

// forecastView is both the JSON shape of `trvl forecast` and the input to its
// table renderer. Position, FirstSeen, LastSeen and Curve are nil when no
// price in the quote's currency exists.
type forecastView struct {
	Route                 string                `json:"route"`
	Kind                  string                `json:"kind"`
	Date                  string                `json:"date"`
	Price                 float64               `json:"price"`
	Currency              string                `json:"currency"`
	CurrencySource        string                `json:"currency_source"` // "flag" or "preference"
	Reason                string                `json:"reason"`          // ok | not_confident | no_history | no_history_in_currency
	Position              *pricesignal.Position `json:"position"`
	FirstSeen             *time.Time            `json:"first_seen"`
	LastSeen              *time.Time            `json:"last_seen"`
	CurrenciesWithHistory []string              `json:"currencies_with_history,omitempty"`
	DroppedOtherCurrency  int                   `json:"dropped_other_currency"`
	Curve                 *forecast.Curve       `json:"curve"`
}

// buildForecastView selects the history for one trip and places price in it.
// Flights add the one-way watch on the same trip with the most usable points;
// round-trip watches price the return too, and taking a single watch keeps
// two watches polling one trip from counting each fare twice.
func buildForecastView(kind, route, date string, price float64, currency, source string,
	routePts []watch.PricePoint, watches []watch.Watch, history func(id string) []watch.PricePoint) forecastView {
	currency = strings.ToUpper(strings.TrimSpace(currency))
	v := forecastView{Route: route, Kind: kind, Date: date, Price: price, Currency: currency, CurrencySource: source}

	pts := usablePoints(routePts)
	others := map[string]bool{}
	if kind == "flight" {
		if origin, dest, ok := splitForecastRoute(route); ok {
			// Pick the watch with the most points in the quote's currency;
			// ties go to the lower ID so the choice does not depend on order.
			var best []watch.PricePoint
			bestN, bestID := 0, ""
			for _, w := range watches {
				if !strings.EqualFold(w.Type, "flight") || w.ReturnDate != "" || w.DepartDate != date ||
					!strings.EqualFold(w.Origin, origin) || !strings.EqualFold(w.Destination, dest) {
					continue
				}
				s := usablePoints(history(w.ID))
				n := 0
				for _, p := range s {
					if c := strings.ToUpper(p.Currency); c == currency {
						n++
					} else {
						others[c] = true
					}
				}
				if n > bestN || (n == bestN && n > 0 && w.ID < bestID) {
					best, bestN, bestID = s, n, w.ID
				}
			}
			pts = append(pts, best...)
		}
	}

	var matched []watch.PricePoint
	for _, p := range pts {
		if c := strings.ToUpper(p.Currency); c == currency {
			matched = append(matched, p)
		} else {
			others[c] = true
			v.DroppedOtherCurrency++
		}
	}
	if len(matched) == 0 {
		v.Reason = "no_history"
		if len(others) > 0 {
			v.Reason = "no_history_in_currency"
			for c := range others {
				v.CurrenciesWithHistory = append(v.CurrenciesWithHistory, c)
			}
			sort.Strings(v.CurrenciesWithHistory)
		}
		return v
	}

	sort.SliceStable(matched, func(i, j int) bool { return matched[i].Timestamp.Before(matched[j].Timestamp) })
	prices := make([]float64, len(matched))
	for i, p := range matched {
		prices[i] = p.Price
	}
	pos := pricesignal.Compute(prices, price, 0)
	curve := forecast.HistogramOf(prices, 12, price)
	first, last := matched[0].Timestamp, matched[len(matched)-1].Timestamp
	v.Position, v.Curve, v.FirstSeen, v.LastSeen = &pos, &curve, &first, &last
	v.Reason = "ok"
	if !pos.Confident {
		v.Reason = "not_confident"
	}
	return v
}

// usablePoints drops points that cannot be compared with a quote: no
// currency, or a price that is not a finite positive number.
func usablePoints(in []watch.PricePoint) []watch.PricePoint {
	var out []watch.PricePoint
	for _, p := range in {
		if strings.TrimSpace(p.Currency) != "" && p.Price > 0 && !math.IsInf(p.Price, 0) {
			out = append(out, p)
		}
	}
	return out
}

func renderForecastView(w io.Writer, v forecastView) {
	_, _ = fmt.Fprintf(w, "Price position for %s [%s, %s] @ %.2f %s\n", v.Route, v.Kind, v.Date, v.Price, v.Currency)
	if v.CurrencySource == "preference" {
		_, _ = fmt.Fprintf(w, "  (%s is your display currency; pass --currency if the quote is in another)\n", v.Currency)
	}
	switch v.Reason {
	case "no_history":
		_, _ = fmt.Fprintf(w, "  No prices recorded for this trip yet. Search the route or watch it to start a history.\n")
		return
	case "no_history_in_currency":
		_, _ = fmt.Fprintf(w, "  No prices recorded in %s. History exists in %s: rerun with that --currency and a price in it.\n",
			v.Currency, strings.Join(v.CurrenciesWithHistory, ", "))
		return
	}
	p := v.Position
	_, _ = fmt.Fprintf(w, "  Seen:          %d prices, %s to %s\n", p.Observations, v.FirstSeen.Format("2006-01-02"), v.LastSeen.Format("2006-01-02"))
	_, _ = fmt.Fprintf(w, "  Low/med/high:  %.2f / %.2f / %.2f\n", p.Low, p.Median, p.High)
	_, _ = fmt.Fprintf(w, "  vs median:     %+.1f%%\n", p.VsMedianPct)
	if v.Reason == "not_confident" {
		_, _ = fmt.Fprintf(w, "  Verdict:       not enough history yet (%d of %d prices)\n", p.Observations, pricesignal.DefaultConfidenceFloor)
	} else {
		_, _ = fmt.Fprintf(w, "  Verdict:       %s (%s)\n", p.Band, p.Verdict)
	}
	if v.DroppedOtherCurrency > 0 {
		_, _ = fmt.Fprintf(w, "  Skipped:       %d prices in other currencies\n", v.DroppedOtherCurrency)
	}
	if v.Curve != nil && len(v.Curve.Buckets) > 0 {
		_, _ = fmt.Fprintf(w, "\n  Distribution (▏ = your price):\n  %s\n  range %.0f .. %.0f\n", renderSparkline(*v.Curve), v.Curve.Min, v.Curve.Max)
	}
}

// renderSparkline draws one bar per bucket, scaled to 8 levels, with ▏ before
// the bucket that holds the quote. A quote outside the observed range gets no
// marker; a quote at the maximum belongs to the last bucket.
func renderSparkline(c forecast.Curve) string {
	if len(c.Buckets) == 0 {
		return "(no data)"
	}
	peak := 0
	for _, n := range c.Buckets {
		peak = max(peak, n)
	}
	if peak == 0 {
		return strings.Repeat("·", len(c.Buckets))
	}
	marker := -1
	if c.Threshold >= c.Min && c.Threshold <= c.Max {
		marker = 0
		if c.Max > c.Min {
			// Same arithmetic as forecast.HistogramOf, so the quote lands in
			// the bucket an equal observed price was counted in.
			width := (c.Max - c.Min) / float64(len(c.Buckets))
			marker = min(int((c.Threshold-c.Min)/width), len(c.Buckets)-1)
		}
	}
	bars := []rune("▁▂▃▄▅▆▇█")
	var b strings.Builder
	for i, n := range c.Buckets {
		if i == marker {
			b.WriteRune('▏')
		}
		b.WriteRune(bars[n*(len(bars)-1)/peak])
	}
	return b.String()
}
