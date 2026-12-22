package flights

import (
	"context"
	"fmt"
	"math"
	"strings"

	"github.com/MikkoParkkola/trvl/internal/models"
	"github.com/MikkoParkkola/trvl/internal/preferences"
)

// MIK-11533: one ranking currency for a search. Every fare a provider returns
// is converted into it before anything is compared, filtered or shown, by the
// one function below. A fare that cannot be converted (no currency, or no rate)
// is never ranked and never filtered by a number of another currency: it is
// shown apart, in UnrankedFares.

// defaultRankingCurrency is the ranking currency when nothing names one and the
// user has no display currency.
const defaultRankingCurrency = "EUR"

// displayCurrency is the user's display currency preference ("" when it cannot
// be read); a variable so tests stay off the user's home.
var displayCurrency = func() string {
	prefs, err := preferences.Load()
	if err != nil || prefs == nil {
		return ""
	}
	return prefs.DisplayCurrency
}

// resolveRankingCurrency is the one currency a search ranks, budgets and shows
// in, for the one-way search, the provider list and the round trip alike:
// the caller's own (RankingCurrency, the CLI's --currency, else Currency, the
// market currency, which the MCP tool sets from its currency argument), else
// the user's display currency preference (EUR by default), else EUR. The same
// rule serves every search of one command, so two legs of a trip rank in one
// currency without coordinating. The result is upper case.
//
// One guard keeps an exchange-rate failure from emptying a result: when every
// priced fare already shares one currency and no rate from it to the chosen
// currency exists, the fares are ranked unconverted in their own currency and
// the second return value says so.
func resolveRankingCurrency(ctx context.Context, opts SearchOptions, pools ...[]models.FlightResult) (cur, note string) {
	cur = defaultRankingCurrency
	for _, c := range []string{opts.RankingCurrency, opts.Currency, displayCurrency()} {
		if c = strings.ToUpper(strings.TrimSpace(c)); c != "" {
			cur = c
			break
		}
	}
	shared := ""
	for _, rows := range pools {
		for _, f := range rows {
			c := strings.ToUpper(strings.TrimSpace(f.Currency))
			if f.Price <= 0 || c == "" {
				continue
			}
			if shared != "" && shared != c {
				return cur, ""
			}
			shared = c
		}
	}
	if shared == "" || shared == cur {
		return cur, ""
	}
	if amount, got := flightCurrencyConverter(ctx, 1, shared, cur); strings.EqualFold(got, cur) && amount > 0 {
		return cur, ""
	}
	return shared, fmt.Sprintf("no exchange rate from %s to %s: fares are ranked in %s, unconverted", shared, cur, shared)
}

// convertFare returns f in cur, with the amount and currency the source quoted
// kept in OriginalPrice and OriginalCurrency, and whether f is now comparable.
// A fare with no price is left as it is and counts as comparable: it is shown
// as unpriced, never ranked. A fare already in cur (any letter case) is left
// byte for byte. A priced fare with no currency, or with no rate to cur, is
// returned unchanged and not comparable.
func convertFare(ctx context.Context, f models.FlightResult, cur string, conv currencyConverter) (models.FlightResult, bool) {
	if f.Price <= 0 || strings.EqualFold(f.Currency, cur) {
		return f, true
	}
	if f.Currency == "" || conv == nil {
		return f, false
	}
	amount, got := conv(ctx, f.Price, f.Currency, cur)
	if !strings.EqualFold(got, cur) || amount <= 0 {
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
	note     string // why the ranking currency is not the chosen one, "" normally
	conv     currencyConverter
	unranked []models.FlightResult
}

// newResolvedIntake is an intake in the currency resolveRankingCurrency picks
// for opts and the fares in pools.
func newResolvedIntake(ctx context.Context, opts SearchOptions, pools ...[]models.FlightResult) *fareIntake {
	cur, note := resolveRankingCurrency(ctx, opts, pools...)
	return &fareIntake{ctx: ctx, cur: cur, note: note, conv: flightCurrencyConverter}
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

// googleRowsWithCurrency gives a priced Google row whose currency the page left
// undetected a currency only from the market the page was asked in (market,
// when the caller named one) or, when the page's priced rows that do name one
// all name the same, from them. A mixed page, or one that names none, leaves
// the row without a currency, shown apart: inventing one would rank a number
// that may not be in it.
func googleRowsWithCurrency(rows []models.FlightResult, market string) []models.FlightResult {
	cur := strings.ToUpper(strings.TrimSpace(market))
	if cur == "" {
		for _, f := range rows {
			c := strings.ToUpper(strings.TrimSpace(f.Currency))
			if f.Price <= 0 || c == "" {
				continue
			}
			if cur != "" && cur != c {
				return rows
			}
			cur = c
		}
	}
	return assumeCurrency(rows, cur)
}

// budgetNote explains an empty result that only the price limit caused: some
// ranked fare that passes every other filter exists above opts.MaxPrice, none is
// within it, and nothing was shown (shown is the number of fares the search
// kept). "" otherwise.
func budgetNote(opts SearchOptions, cur string, ranked []models.FlightResult, shown int) string {
	if opts.MaxPrice <= 0 || shown > 0 {
		return ""
	}
	noBudget := opts
	noBudget.MaxPrice = 0
	eligible := filterFlightResults(ranked, noBudget)
	cheapest := models.CheapestPriced(eligible)
	if cheapest < 0 || len(withinBudget(eligible, opts)) > 0 {
		return ""
	}
	over := 0
	for _, f := range eligible {
		if f.Price > 0 {
			over++
		}
	}
	plural := "s"
	if over == 1 {
		plural = ""
	}
	price := fmt.Sprintf("%.0f", eligible[cheapest].Price)
	if math.Round(eligible[cheapest].Price) <= float64(opts.MaxPrice) {
		// Rounded, it would read as no more than the limit it exceeds.
		price = fmt.Sprintf("%.2f", eligible[cheapest].Price)
	}
	return fmt.Sprintf("%d fare%s above the %d %s limit; the cheapest is %s %s", over, plural, opts.MaxPrice, cur, price, cur)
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
