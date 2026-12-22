package flights

import (
	"context"
	"fmt"
	"math"
	"slices"
	"strconv"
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
// currency without coordinating. The result is upper case. A fare with no rate
// to it is never ranked in another currency: it is listed apart.
func resolveRankingCurrency(opts SearchOptions) string {
	for _, c := range []string{opts.RankingCurrency, opts.Currency, displayCurrency()} {
		if c = strings.ToUpper(strings.TrimSpace(c)); c != "" {
			return c
		}
	}
	return defaultRankingCurrency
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
	conv     currencyConverter
	unranked []models.FlightResult
}

func newFareIntake(ctx context.Context, cur string) *fareIntake {
	return &fareIntake{ctx: ctx, cur: cur, conv: flightCurrencyConverter}
}

// currencyNote says why fares are listed apart when some have a currency but no
// exchange rate to the ranking currency; "" when none is in that case.
func (in *fareIntake) currencyNote() string {
	var codes []string
	for _, f := range in.unranked {
		c := strings.ToUpper(strings.TrimSpace(f.Currency))
		if f.Price > 0 && c != "" && !slices.Contains(codes, c) {
			codes = append(codes, c)
		}
	}
	if len(codes) == 0 {
		return ""
	}
	return fmt.Sprintf("no exchange rate from %s to %s: fares listed apart, not ranked", strings.Join(codes, ", "), in.cur)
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
	return budgetNoteText(float64(opts.MaxPrice), cur, over, eligible[cheapest].Price)
}

// budgetNoteText words the note: over fares above the limit, the cheapest at
// cheapest. The limit reads as the number applied (cents when it has them), the
// cheapest fare in cents when rounding would hide that it is above the limit.
func budgetNoteText(limit float64, cur string, over int, cheapest float64) string {
	plural := "s"
	if over == 1 {
		plural = ""
	}
	price := fmt.Sprintf("%.0f", cheapest)
	if math.Round(cheapest) <= limit {
		// Rounded, it would read as no more than the limit it exceeds.
		price = fmt.Sprintf("%.2f", cheapest)
	}
	return fmt.Sprintf("%d fare%s above the %s %s limit; the cheapest is %s %s", over, plural, strconv.FormatFloat(math.Round(limit*100)/100, 'f', -1, 64), cur, price, cur)
}

// appendBookDirect adds the book-direct alternatives to the merged fares: each
// converted like every fare (one that cannot be goes apart), held to the budget
// and sorted in with the rest.
func appendBookDirect(merged, alts []models.FlightResult, intake *fareIntake, opts SearchOptions) []models.FlightResult {
	alts = withinBudget(intake.take(alts), opts)
	if len(alts) == 0 {
		return merged
	}
	merged = append(merged, alts...)
	sortFlightResults(merged, opts.SortBy)
	return merged
}

// plausibleDistinct is the fares the search would show, ignoring price: those
// that pass its plausibility rules, with one itinerary offered by several
// sources counted once. A budget note counts these, so it never promises a
// fare the search would drop.
func plausibleDistinct(rows []models.FlightResult, origin, destination, returnDate string) []models.FlightResult {
	kept, _ := dropImplausible(append([]models.FlightResult(nil), rows...), origin, destination, returnDate)
	return models.ResolveFlightSources(kept)
}

// shownApart is what a result lists as UnrankedFares: the fares gathered so
// far, held to the search's non-price filters like the ranked rows (a fare with
// no rate has no price to compare with the budget), then bounded as the round
// trip's section is. The second value counts the fares the bound leaves out.
func (in *fareIntake) shownApart(opts SearchOptions) (shown []models.FlightResult, omitted int) {
	if len(in.unranked) == 0 {
		return nil, 0
	}
	noBudget := opts
	noBudget.MaxPrice = 0
	rows := filterFlightResults(in.unranked, noBudget)
	if len(rows) == 0 {
		return nil, 0
	}
	shown = unrankedSection(rows)
	return shown, len(rows) - len(shown)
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
