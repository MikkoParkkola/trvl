package flights

import (
	"context"
	"strings"

	"github.com/MikkoParkkola/trvl/internal/models"
)

// MIK-11533: one ranking currency for a search. Every fare a provider returns
// is converted into it before anything is compared, filtered or shown, by the
// one function below. A fare that cannot be converted (no currency, or no rate)
// is never ranked and never filtered by a number of another currency: it is
// shown apart, in UnrankedFares.

// defaultRankingCurrency is the ranking currency when the caller names none.
// It is never taken from a row: a row's currency is whatever its source used.
const defaultRankingCurrency = "EUR"

// rankingCurrency is the currency the search ranks, filters by budget and
// shows in: RankingCurrency, else Currency (Google's market parameter, which
// the MCP tool also sets from its currency argument), else EUR.
func rankingCurrency(opts SearchOptions) string {
	for _, c := range []string{opts.RankingCurrency, opts.Currency} {
		if c = strings.ToUpper(strings.TrimSpace(c)); c != "" {
			return c
		}
	}
	return defaultRankingCurrency
}

// convertFare returns f in cur, with the amount and currency the source quoted
// kept in OriginalPrice and OriginalCurrency, and whether f is now comparable.
// A fare with no price is left as it is and counts as comparable: it is shown
// as unpriced, never ranked. A priced fare with no currency, or with no rate to
// cur, is returned unchanged and not comparable.
func convertFare(ctx context.Context, f models.FlightResult, cur string, conv currencyConverter) (models.FlightResult, bool) {
	if f.Price <= 0 || f.Currency == cur {
		return f, true
	}
	if f.Currency == "" || conv == nil {
		return f, false
	}
	amount, got := conv(ctx, f.Price, f.Currency, cur)
	if got != cur || amount <= 0 {
		return f, false
	}
	if f.ComparablePrice > 0 {
		f.ComparablePrice *= amount / f.Price
	}
	// The first conversion's source is the quote; a later one must not
	// replace it with an intermediate amount.
	if f.OriginalCurrency == "" {
		f.OriginalPrice, f.OriginalCurrency = f.Price, f.Currency
	}
	f.Price, f.Currency = amount, cur
	return f, true
}

// ingestFares converts every row to cur and splits the result: the rows that
// can be compared, in their order, and the fares that cannot, unchanged. It is
// the one place fares enter a search result; the caller keeps both halves.
func ingestFares(ctx context.Context, rows []models.FlightResult, cur string, conv currencyConverter) (ranked, unranked []models.FlightResult) {
	for _, f := range rows {
		if converted, ok := convertFare(ctx, f, cur, conv); ok {
			ranked = append(ranked, converted)
		} else {
			unranked = append(unranked, converted)
		}
	}
	return ranked, unranked
}

// fareIntake gathers what the providers of one search hand in: each call
// converts the rows it is given and keeps the fares that could not be converted
// for the result's UnrankedFares.
type fareIntake struct {
	ctx      context.Context
	cur      string
	conv     currencyConverter
	unranked []models.FlightResult
}

func newFareIntake(ctx context.Context, cur string) *fareIntake {
	return &fareIntake{ctx: ctx, cur: cur, conv: flightCurrencyConverter}
}

// take converts rows and returns the ones that can be compared.
func (in *fareIntake) take(rows []models.FlightResult) []models.FlightResult {
	ranked, unranked := ingestFares(in.ctx, rows, in.cur, in.conv)
	in.unranked = append(in.unranked, unranked...)
	return ranked
}

// takeGoogle is take for Google's rows. Google's page can leave a fare's
// currency undetected; the page was asked for in the market currency (market,
// when the caller named one), else it answered in the currency its other rows
// name, so an undetected fare takes that currency. When neither says what the
// currency is, a priced row is not comparable and is shown apart: inventing a
// currency would rank a number that may not be in it.
func (in *fareIntake) takeGoogle(rows []models.FlightResult, market string) []models.FlightResult {
	cur := market
	for _, f := range rows {
		if cur == "" {
			cur = f.Currency
		}
	}
	return in.take(assumeCurrency(rows, cur))
}

// shownApart is what a result lists as UnrankedFares: the fares gathered so
// far, held to the search's non-price filters like the ranked rows (a fare with
// no rate has no price to compare with the budget), then bounded as the round
// trip's section is.
func (in *fareIntake) shownApart(opts SearchOptions) []models.FlightResult {
	if len(in.unranked) == 0 {
		return nil
	}
	noBudget := opts
	noBudget.MaxPrice = 0
	rows := filterFlightResults(in.unranked, noBudget)
	if len(rows) == 0 {
		return nil
	}
	return unrankedSection(rows)
}

// overBudget reports a fare dearer than opts.MaxPrice. The fare is already in
// the ranking currency, so the ceiling is compared with the converted price;
// one predicate serves the merge's filter and the provider list's.
func overBudget(f models.FlightResult, opts SearchOptions) bool {
	return opts.MaxPrice > 0 && f.Price > float64(opts.MaxPrice)
}

// withinBudget keeps the rows at or under opts.MaxPrice.
func withinBudget(rows []models.FlightResult, opts SearchOptions) []models.FlightResult {
	if opts.MaxPrice <= 0 {
		return rows
	}
	kept := rows[:0:0]
	for _, f := range rows {
		if !overBudget(f, opts) {
			kept = append(kept, f)
		}
	}
	return kept
}

// assumeCurrency returns rows with cur on every priced row that names no
// currency. Google's page can leave a fare's currency undetected; the page was
// asked for in a market currency, so such a fare is in that currency, and
// without this it would be shown apart although it is the main source's row.
// The rows are copied: they may belong to a result shared with other callers.
func assumeCurrency(rows []models.FlightResult, cur string) []models.FlightResult {
	if cur == "" {
		return rows
	}
	out := append([]models.FlightResult(nil), rows...)
	for i := range out {
		if out[i].Price > 0 && out[i].Currency == "" {
			out[i].Currency = cur
		}
	}
	return out
}

// nativeFares converts native round-trip rows for the composer. A row that
// cannot be converted stays in the slice, after the converted ones and
// unchanged: the composer takes every row in through roundTripIngest, which
// shows it apart. The count of converted rows is returned so a caller can filter
// only those by a budget in the ranking currency.
func nativeFares(ctx context.Context, rows []models.FlightResult, cur string) (all []models.FlightResult, ranked int) {
	if cur == "" {
		return rows, len(rows)
	}
	converted, unconverted := ingestFares(ctx, rows, cur, flightCurrencyConverter)
	return append(converted, unconverted...), len(converted)
}
