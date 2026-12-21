package flights

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"github.com/MikkoParkkola/trvl/internal/models"
)

// One currency per round trip (MIK-11488 RT.2). Every fare the composer
// receives is converted to the ranking currency on entry, before any pairing,
// cap or merge, so no fare outranks another by a smaller number in a weaker
// currency. A fare with no rate, or no currency, is never paired, summed or
// ranked: it is shown apart, in the result's unranked_fares.

const (
	unrankedPerCurrency = 5
	unrankedTotal       = 10
	noteUnranked        = "fares with no currency, or none convertible to the ranking currency, are listed apart in unranked_fares: not converted, not compared"
)

// redProofRT2Off turns the ingest off for the red-proof head only; the next
// commit removes it.
const redProofRT2Off = true

// roundTripRankingCurrency is the user's currency, else the one Google's
// native round-trip page answered in, else EUR.
func roundTripRankingCurrency(opts SearchOptions, googleRT []models.FlightResult) string {
	if opts.Currency != "" {
		return opts.Currency
	}
	if len(googleRT) > 0 && googleRT[0].Currency != "" {
		return googleRT[0].Currency
	}
	return "EUR"
}

// rowLedger maps each row id the round trip received to its source, so the
// rows shown can be counted per source, each row once.
type rowLedger map[string]string

// roundTripIngest gives each row an id (source#response#index) in ledger and
// returns copies: the rows in cur, or converted to it, and the rest.
func roundTripIngest(ctx context.Context, ledger rowLedger, rows []models.FlightResult, cur, response string) (ranked, unranked []models.FlightResult) {
	for i, f := range rows {
		if redProofRT2Off {
			ranked = append(ranked, f)
			continue
		}
		src := f.Provider
		if src == "" {
			src = "unknown"
		}
		id := fmt.Sprintf("%s#%s#%d", src, response, i)
		ledger[id] = src
		f.SourceRows = []string{id}
		if f.Currency != cur && f.Currency != "" && f.Price > 0 {
			amt, got := flightCurrencyConverter(ctx, f.Price, f.Currency, cur)
			if got == cur && amt > 0 {
				f.ComparablePrice *= amt / f.Price
				f.Price, f.Currency = amt, cur
			}
		}
		if f.Currency == cur {
			ranked = append(ranked, f)
		} else {
			unranked = append(unranked, f)
		}
	}
	return ranked, unranked
}

// noteRoundTripRows finishes the composer status: a line when fares are
// shown apart, and the per-source count of rows the result leaves out
// (shown = the table, a pair's legs, the unranked section). A table that
// lacks a source's rows must never read as if that source answered nothing.
func noteRoundTripRows(st *models.ProviderStatus, ledger rowLedger, ranked, unranked []models.FlightResult) {
	var notes []string
	if st.FixHint != "" {
		notes = append(notes, st.FixHint)
	}
	if len(unranked) > 0 {
		notes = append(notes, noteUnranked)
	}
	if left := ledger.leftOutNote(ranked, unranked); left != "" {
		notes = append(notes, left)
		st.FixHintCode = models.FixHintRowsLeftOut
	}
	st.FixHint = strings.Join(notes, "; ")
}

// unrankedSection is what the round trip shows of its unranked fares:
// ordered by currency code, then price, at most unrankedPerCurrency of one
// currency and unrankedTotal in all.
func unrankedSection(rows []models.FlightResult) []models.FlightResult {
	sorted := append([]models.FlightResult(nil), rows...)
	sort.SliceStable(sorted, func(i, j int) bool {
		if sorted[i].Currency != sorted[j].Currency {
			return sorted[i].Currency < sorted[j].Currency
		}
		return sorted[i].Price < sorted[j].Price
	})
	var shown []models.FlightResult
	perCurrency := map[string]int{}
	for _, f := range sorted {
		if len(shown) == unrankedTotal {
			break
		}
		if perCurrency[f.Currency] < unrankedPerCurrency {
			perCurrency[f.Currency]++
			shown = append(shown, f)
		}
	}
	return shown
}

// leftOutNote names each source with rows received but not shown, as
// "source N of M", counting distinct row ids: a leg used by two pairs is one
// row. Empty when every row is shown.
func (l rowLedger) leftOutNote(shown ...[]models.FlightResult) string {
	seen := map[string]bool{}
	for _, rows := range shown {
		for _, f := range rows {
			for _, id := range f.SourceRows {
				seen[id] = true
			}
		}
	}
	total, kept := map[string]int{}, map[string]int{}
	for id, src := range l {
		total[src]++
		if seen[id] {
			kept[src]++
		}
	}
	var parts []string
	for src, n := range total {
		if kept[src] < n {
			parts = append(parts, fmt.Sprintf("%s %d of %d", src, n-kept[src], n))
		}
	}
	if len(parts) == 0 {
		return ""
	}
	sort.Strings(parts)
	return "rows received but not in this result, per source: " + strings.Join(parts, ", ")
}
