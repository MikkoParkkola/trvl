package trip

import (
	"context"
	"fmt"
	"strings"

	"github.com/MikkoParkkola/trvl/internal/destinations"
	"github.com/MikkoParkkola/trvl/internal/models"
)

// convertCurrency converts an amount; tests replace it so they need no rates.
var convertCurrency = destinations.ConvertCurrency

// oneCurrency puts a date range's prices in one currency so they can be
// ranked and averaged: target when set, else the range's most common
// currency. A range priced day by day can quote days in different
// currencies. A day that cannot be converted is left out and named in note,
// never relabelled with a currency it was not priced in.
func oneCurrency(ctx context.Context, dates []models.DatePriceResult, target string) (out []models.DatePriceResult, note string) {
	if target == "" {
		target = commonCurrency(dates)
	}
	var left []string
	for _, d := range dates {
		if d.Currency == target || d.Price <= 0 {
			out = append(out, d)
			continue
		}
		if d.Currency == "" {
			// A fare whose currency is unknown cannot be compared or labelled.
			left = append(left, d.Date+" (currency unknown)")
			continue
		}
		amount, cur := convertCurrency(ctx, d.Price, d.Currency, target)
		if cur != target {
			left = append(left, d.Date+" ("+d.Currency+")")
			continue
		}
		d.Price, d.Currency = amount, target
		out = append(out, d)
	}
	if len(left) > 0 {
		note = fmt.Sprintf("Left out, no exchange rate to %s: %s.", target, strings.Join(left, ", "))
	}
	return out, note
}

// commonCurrency is the currency most priced days use; of currencies with the
// same count, the one seen first wins.
func commonCurrency(dates []models.DatePriceResult) string {
	count := map[string]int{}
	var order []string
	for _, d := range dates {
		if d.Currency == "" || d.Price <= 0 {
			continue
		}
		if count[d.Currency] == 0 {
			order = append(order, d.Currency)
		}
		count[d.Currency]++
	}
	best := ""
	for _, c := range order {
		if best == "" || count[c] > count[best] {
			best = c
		}
	}
	return best
}

// joinNotes joins the non-empty notes with a space.
func joinNotes(notes ...string) string {
	var kept []string
	for _, n := range notes {
		if n != "" {
			kept = append(kept, n)
		}
	}
	return strings.Join(kept, " ")
}
