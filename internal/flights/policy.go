package flights

import (
	"context"
	"fmt"
	"strings"

	"github.com/MikkoParkkola/trvl/internal/models"
	"github.com/MikkoParkkola/trvl/internal/preferences"
)

// joinNotes puts a second reason after an existing note.
func joinNotes(existing, more string) string {
	if existing == "" {
		return more
	}
	return existing + "; " + more
}

// budgetInFaresCurrency is the saved flight budget in the currency of the fares
// it is compared with. The budget is in the user's display currency (EUR when
// none is saved). A search ranks every fare in one currency, so the fares'
// currency is that one; the budget is converted to it. Fares that name no
// currency, or more than one, have nothing to convert to: the budget is not
// applied (0, no limit), never as a bare number. 0 as well when there is no
// rate into the fares' currency. The second value is the reason the budget was
// not applied, "" when it was.
func budgetInFaresCurrency(flights []models.FlightResult, prefs *preferences.Preferences) (float64, string) {
	budget := prefs.BudgetFlightMax
	if budget <= 0 || len(flights) == 0 {
		return budget, ""
	}
	display := strings.ToUpper(strings.TrimSpace(prefs.DisplayCurrency))
	if display == "" {
		display = defaultRankingCurrency
	}
	cur := strings.ToUpper(strings.TrimSpace(flights[0].Currency))
	for _, f := range flights {
		if strings.ToUpper(strings.TrimSpace(f.Currency)) != cur {
			cur = ""
			break
		}
	}
	if cur == "" {
		return 0, "saved flight budget not applied: the fares do not share one known currency"
	}
	if cur == display {
		return budget, ""
	}
	converted, got := flightCurrencyConverter(context.Background(), budget, display, cur)
	if !strings.EqualFold(got, cur) || converted <= 0 {
		return 0, fmt.Sprintf("saved flight budget not applied: no exchange rate from %s to %s", display, cur)
	}
	return converted, ""
}

// ApplySharedFlightPolicy applies the preference-derived post-search filter
// chain that BOTH the CLI (cmd/trvl) and the MCP surface (mcp/tools_flights)
// must run IDENTICALLY: budget ceiling, time-of-day window, and frequent-flyer
// bag-allowance adjustment. Count is kept consistent with the filtered set.
//
// This is the single source of truth for that policy. It was extracted (trvl
// #452 follow-up) because the two surfaces previously hand-maintained separate
// copies of this chain, and the copies drifted — the exact class of bug behind
// the #452 MaxPrice truncation, the earlier PreferredAlliance merge-zero
// regression, and the CabinClass parity gap. One implementation cannot drift.
//
// skipBudgetPref: pass true when the caller already applied an EXPLICIT price
// ceiling (CLI `--max-price` flag / MCP `max_price` arg). In that case the
// preference-derived budget filter is skipped to avoid double-constraining the
// result; the time-of-day and bag adjustments still apply. This matches the
// CLI's long-standing behavior and brings the MCP surface into line with it.
func ApplySharedFlightPolicy(result *models.FlightSearchResult, prefs *preferences.Preferences, skipBudgetPref bool) {
	// Every surface runs this step, so every flight link is labelled here,
	// whatever the preferences say (MIK-11197).
	if result != nil {
		models.AnnotateFlightBookingURLKinds(result.Flights)
		models.AnnotateFlightBookingURLKinds(result.UnrankedFares)
	}
	if prefs == nil || result == nil || !result.Success {
		return
	}
	if !skipBudgetPref {
		budget, unapplied := budgetInFaresCurrency(result.Flights, prefs)
		result.Flights = FilterFlightsByBudget(result.Flights, budget)
		if unapplied != "" {
			result.CurrencyNote = joinNotes(result.CurrencyNote, unapplied)
		}
	}
	// #473: split the time-of-day window into a SOFT window plus a hard-floor
	// tolerance. Flights just outside the window are KEPT (near-misses) rather
	// than silently dropped; only flights beyond the tolerance are removed. The
	// near-misses are down-ranked by the scoring factor
	// FactorTimeHardFloorCompliance, so the honest set is surfaced without a
	// synthetic provider status muddying the raw provider counts.
	kept, _, _ := FilterFlightsByTimeWindow(
		result.Flights, prefs.FlightTimeEarliest, prefs.FlightTimeLatest, prefs.FlightTimeHardFloor)
	result.Flights = kept
	result.Flights = AdjustBagAllowance(result.Flights, prefs.FrequentFlyerPrograms)

	// #469: inject concrete, bookable hack-derived candidates (e.g. rail+fly
	// from rail-station origins) into the ranked Flights when the HackSaving
	// carries real results (never estimates) and the category is not
	// suppressed via preferences. Advisory-only savings stay out of the
	// bookable list.
	if hs := result.HackSaving; hs != nil && len(hs.Candidates) > 0 {
		if !prefs.HackSuppressed(hs.Type) {
			for _, c := range hs.Candidates {
				f := c // copy
				// Ensure the tradeoff annotation is present on promoted candidate.
				hasNote := false
				for _, w := range f.Warnings {
					if strings.Contains(w, "[rail+fly]") {
						hasNote = true
						break
					}
				}
				if !hasNote {
					f.Warnings = append(f.Warnings, "[rail+fly] throwaway train leg; board/exit at the hub airport")
				}
				result.Flights = append(result.Flights, f)
			}
		}
	}

	result.Count = len(result.Flights)
}
