package hotels

import (
	"math"
	"strings"

	"github.com/MikkoParkkola/trvl/internal/models"
)

// Budget tiers for a room's displayed price against a traveller's per-night cap.
const (
	budgetWithin      = "within"
	budgetOver        = "over"
	budgetNotCompared = "not_compared"
)

// budgetSummary counts how a hotel's rooms sat against the cap, so the caller
// can compose the right traveller notice.
type budgetSummary struct {
	within      int
	over        int
	notCompared int
	comparable  int // within+over: rooms whose payable price was confirmed in the cap currency
}

// currencyConvFn converts amount from one currency to another; ok is false when
// the pair cannot be converted (unknown rate, unavailable source).
type currencyConvFn func(amount float64, from, to string) (float64, bool)

// minorUnitFactor is the number of minor units in one major unit of a currency,
// so amounts can be compared as integers and float rounding never flips an
// exact boundary (19.90 * 3 vs 59.70). Most currencies have 2 decimals; a few
// have 0 or 3. Unknown codes default to 2 — the common case.
func minorUnitFactor(cur string) float64 {
	switch cur {
	case "JPY", "KRW", "VND", "CLP", "ISK", "HUF", "TWD", "UGX", "XAF", "XOF":
		return 1
	case "BHD", "KWD", "OMR", "TND", "JOD", "IQD", "LYD":
		return 1000
	default:
		return 100
	}
}

func toMinor(amount, factor float64) int64 {
	return int64(math.Round(amount * factor))
}

// classifyRoomBudget decides how one room's displayed, bookable price sits
// against capPerNight (denominated in capCurrency). nights is the stay length,
// needed only for a stay-total price basis. conv converts currencies.
//
// Honest by construction: a room is budgetWithin/budgetOver only when its
// payable, room-level price can be confirmed in the cap currency; anything
// uncertain is budgetNotCompared, never budgetWithin. Occupancy applicability
// is a separate concern (not budget) and out of scope here; the room-level
// provenance gate below already excludes property-level lead-in prices.
func classifyRoomBudget(r models.Room, capPerNight float64, capCurrency string, nights int, conv currencyConvFn) string {
	capCur := strings.ToUpper(strings.TrimSpace(capCurrency))
	if capPerNight <= 0 || capCur == "" {
		return budgetNotCompared
	}
	// Provenance: only a room-level or verified price names a bookable room rate.
	if r.PriceConfidence != models.PriceConfidenceRoomLevel && r.PriceConfidence != models.PriceConfidenceVerified {
		return budgetNotCompared
	}

	// Amount and whether it is a whole-stay total, by the trust-model basis.
	var amount float64
	var isTotal bool
	switch r.PriceBasis {
	case models.PriceBasisTaxInclusiveTotal, models.PriceBasisRoomTotal:
		amount, isTotal = r.TotalPrice, true
	case models.PriceBasisRoomNightly:
		amount, isTotal = r.NightlyPrice, false
		if amount <= 0 {
			amount = r.Price
		}
	default: // lead_in, monthly, unset: not a confirmable per-night room rate
		return budgetNotCompared
	}
	if amount <= 0 {
		return budgetNotCompared
	}
	cur := strings.ToUpper(strings.TrimSpace(r.Currency))
	if cur == "" {
		return budgetNotCompared
	}

	// Taxes: within/over needs a price we can confirm is all-in, so checkout
	// cannot exceed the cap. A tax-inclusive total or an explicit "fees included"
	// qualifies; an explicit "fees extra" qualifies only with the fee amount
	// known (added here); unknown inclusivity (nil) cannot be confirmed all-in
	// and is not_compared.
	switch {
	case r.PriceBasis == models.PriceBasisTaxInclusiveTotal || (r.TaxesFeesIncluded != nil && *r.TaxesFeesIncluded):
		// all-in
	case r.TaxesFeesIncluded != nil && !*r.TaxesFeesIncluded:
		if r.TaxesAndFees <= 0 {
			return budgetNotCompared
		}
		amount += r.TaxesAndFees
	default: // inclusivity unknown
		return budgetNotCompared
	}

	// A stay total can only be judged against the cap with a known night count.
	if isTotal && nights <= 0 {
		return budgetNotCompared
	}

	// Convert to the cap currency; same currency never touches the converter.
	if cur != capCur {
		v, ok := conv(amount, cur, capCur)
		if !ok {
			return budgetNotCompared
		}
		amount = v
	}

	factor := minorUnitFactor(capCur)
	capSide := capPerNight
	if isTotal {
		capSide = capPerNight * float64(nights)
	}
	if toMinor(amount, factor) <= toMinor(capSide, factor) {
		return budgetWithin
	}
	return budgetOver
}

// applyRoomBudget stable-partitions a final room list into within -> over ->
// not_compared, preserving the input order within each tier (so 12054's
// match/fit/price ordering is kept), and returns a summary for the notice. It
// copies before mutating: the caller's slice and its rooms are never reordered
// or marked in place (pre-attached inventory can be cached and shared).
// capPerNight <= 0 means no cap: the list and rooms are returned unchanged.
func applyRoomBudget(rooms []models.Room, capPerNight float64, capCurrency string, nights int, conv currencyConvFn) ([]models.Room, budgetSummary) {
	if capPerNight <= 0 {
		return rooms, budgetSummary{}
	}
	var sum budgetSummary
	within := make([]models.Room, 0, len(rooms))
	over := make([]models.Room, 0, len(rooms))
	notc := make([]models.Room, 0, len(rooms))
	for _, r := range rooms { // r is a value copy; the caller's room is untouched
		switch classifyRoomBudget(r, capPerNight, capCurrency, nights, conv) {
		case budgetWithin:
			r.BudgetStatus = budgetWithin
			sum.within++
			sum.comparable++
			within = append(within, r)
		case budgetOver:
			r.BudgetStatus = budgetOver
			sum.over++
			sum.comparable++
			over = append(over, r)
		default:
			r.BudgetStatus = budgetNotCompared
			sum.notCompared++
			notc = append(notc, r)
		}
	}
	out := make([]models.Room, 0, len(rooms))
	out = append(out, within...)
	out = append(out, over...)
	out = append(out, notc...)
	return out, sum
}
