package hotels

import (
	"context"
	"fmt"
	"math"
	"strconv"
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
	case "JPY", "KRW", "VND", "CLP", "ISK", "UGX", "XAF", "XOF":
		return 1
	case "BHD", "KWD", "OMR", "TND", "JOD", "IQD", "LYD":
		return 1000
	default:
		return 100
	}
}

// toMinorCapFloor rounds the cap DOWN to the minor unit, plus a tiny epsilon so
// an exact boundary (where binary float gives e.g. 5969.9999999998) is not
// pushed a unit under. Flooring (never rounding up) keeps a sub-unit cap such as
// 99.999 from admitting a charge of 100.00 that actually exceeds it.
func toMinorCapFloor(amount, factor float64) int64 {
	return int64(math.Floor(amount*factor + 1e-6))
}

// toMinorCeil rounds an amount UP to the next minor unit, less a tiny epsilon so
// an exact boundary (where binary float gives e.g. 5970.0000000002) is not
// pushed a unit over. Used for the payable amount so a charge fractionally above
// the cap is never labelled within.
func toMinorCeil(amount, factor float64) int64 {
	return int64(math.Ceil(amount*factor - 1e-6))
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
	// A property-level-only match is a price for the hotel, not a nameable room,
	// so it vouches for no room rate however sure its source is (mirrors
	// verifiedRateOf). roomTypeToModelRoom does not apply this downgrade, so the
	// gate belongs here where both the CLI and MCP room paths pass through.
	if r.MatchConfidence == models.RoomInventoryMatchPropertyLevelOnly {
		return budgetNotCompared
	}

	// Amount and whether it is a whole-stay total, by the trust-model basis. A
	// nightly figure is never recovered from the generic Price field: that field
	// may hold a stay total, and comparing a total to a per-night cap would
	// mis-tier. A total basis is judged ONLY from TotalPrice: under a
	// tax-inclusive-total basis a producer's NightlyPrice can be the PRE-TAX rate
	// (agoda_parse.go keeps the comparable headline nightly pre-tax while
	// TotalPrice carries the all-in stay total), so falling back to NightlyPrice
	// there could mark a pre-tax amount all-in. When the figure the basis names is
	// missing, the price cannot be confirmed -> not_compared.
	var amount float64
	var isTotal bool
	switch r.PriceBasis {
	case models.PriceBasisTaxInclusiveTotal, models.PriceBasisRoomTotal:
		if r.TotalPrice <= 0 {
			return budgetNotCompared
		}
		amount, isTotal = r.TotalPrice, true
	case models.PriceBasisRoomNightly:
		if r.NightlyPrice <= 0 {
			return budgetNotCompared
		}
		amount, isTotal = r.NightlyPrice, false
	default: // lead_in, monthly, unset: not a confirmable per-night room rate
		return budgetNotCompared
	}
	cur := strings.ToUpper(strings.TrimSpace(r.Currency))
	if cur == "" {
		return budgetNotCompared
	}

	// Taxes: within/over needs a price we can confirm is all-in, so checkout
	// cannot exceed the cap. An explicit "fees extra" is handled FIRST so a known
	// extra fee is never silently dropped by a tax-inclusive basis flag. The fee
	// (models.Room.TaxesAndFees) is a whole-stay amount (agoda_parse.go), so a
	// nightly amount is folded up to the stay before the fee is added — never mix
	// a per-night rate with a per-stay fee. Then: a tax-inclusive total or an
	// explicit "fees included" is all-in; unknown inclusivity (nil) cannot be
	// confirmed all-in -> not_compared.
	switch {
	case r.TaxesFeesIncluded != nil && !*r.TaxesFeesIncluded:
		if r.TaxesAndFees <= 0 {
			return budgetNotCompared
		}
		if !isTotal {
			if nights <= 0 {
				return budgetNotCompared
			}
			amount = amount * float64(nights)
			isTotal = true
		}
		amount += r.TaxesAndFees
	case r.PriceBasis == models.PriceBasisTaxInclusiveTotal || (r.TaxesFeesIncluded != nil && *r.TaxesFeesIncluded):
		// all-in
	default: // inclusivity unknown
		return budgetNotCompared
	}

	// A stay total can only be judged against the cap with a known night count.
	if isTotal && nights <= 0 {
		return budgetNotCompared
	}

	// Convert to the cap currency; same currency never touches the converter. A
	// missing converter, a failed pair, or a non-positive result cannot confirm a
	// payable price -> not_compared (never a false within from a bad conversion).
	if cur != capCur {
		if conv == nil {
			return budgetNotCompared
		}
		v, ok := conv(amount, cur, capCur)
		if !ok || v <= 0 || math.IsNaN(v) || math.IsInf(v, 0) {
			return budgetNotCompared
		}
		amount = v
	}

	factor := minorUnitFactor(capCur)
	capSide := capPerNight
	if isTotal {
		capSide = capPerNight * float64(nights)
	}
	// Compare at minor-unit (cent) precision, the precision a traveller is
	// actually charged. The payable amount is rounded UP so a charge fractionally
	// over the cap stays over; a tiny epsilon absorbs binary-float dust so an
	// exact-boundary charge (e.g. 3 x 19.90 == 59.70) is not pushed over.
	if toMinorCeil(amount, factor) <= toMinorCapFloor(capSide, factor) {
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

// ApplyRoomBudgetToHotels tiers each hotel's models.Room list against the
// traveller's per-night cap: it sets every room's BudgetStatus, orders
// within-budget rooms first, and recomputes the hotel's budget warnings and
// human notice. capPerNight <= 0 is a no-op, so it runs unconditionally once a
// cap is set — covering enriched, pre-attached and provider-restricted hotels.
// nights is the stay length, needed only for a stay-total price basis. The
// currency converter is built once for the batch.
//
// This is the CLI search path (HotelResult.RoomTypes is what that surface
// serialises). The MCP details tool serialises a different, drill-down room list
// and uses ApplyRoomTypeBudgetToHotel instead; both share the classifyRoomBudget
// evaluator so the two surfaces tier identically.
func ApplyRoomBudgetToHotels(ctx context.Context, hotels []*models.HotelResult, capPerNight float64, capCurrency string, nights int) {
	if capPerNight <= 0 {
		return
	}
	conv := trustConverter(ctx)
	for _, h := range hotels {
		if h == nil {
			continue
		}
		// An empty cap currency mirrors the hotel-level cap filter
		// (search_filter.go priceComparableToTarget): the cap is compared in the
		// row's own currency. Fall back to this hotel's currency so room tiering
		// is consistent with the hotel filter that already let this hotel through.
		effCur := capCurrency
		if strings.TrimSpace(effCur) == "" {
			effCur = h.Currency
		}
		ordered, sum := applyRoomBudget(h.RoomTypes, capPerNight, effCur, nights, conv)
		if len(ordered) > 0 {
			h.RoomTypes = ordered
		}
		// Recompute both from the final list so a re-run never leaves a stale
		// warning or notice (a hotel whose rooms are now all comparable, or a
		// hotel left with no rooms, clears cleanly).
		h.PriceWarnings = withBudgetWarnings(h.PriceWarnings, sum)
		// The notice states the traveller's own limit: use the cap currency they
		// gave (empty prints no code), not the per-hotel comparison fallback.
		h.BudgetNotice = budgetNotice(sum, capPerNight, capCurrency)
	}
}

// ApplyRoomTypeBudgetToHotel tiers a hotel's displayed room list (the drill-down
// RoomType shape the details tool serialises) against the per-night cap: it sets
// each room's BudgetStatus, orders within-budget rooms first, and returns the
// hotel's recomputed budget warnings and human notice. It reuses the same
// evaluator as the CLI path via roomTypeToModelRoom, so the two surfaces tier
// identically. hotelCurrency is this hotel's currency, used when capCurrency is
// empty (mirrors the hotel-level cap filter). capPerNight <= 0 is a no-op.
func ApplyRoomTypeBudgetToHotel(ctx context.Context, rooms []RoomType, existingWarnings []string, capPerNight float64, capCurrency, hotelCurrency string, nights int) ([]RoomType, []string, string) {
	if capPerNight <= 0 {
		return rooms, existingWarnings, ""
	}
	effCur := capCurrency
	if strings.TrimSpace(effCur) == "" {
		effCur = hotelCurrency
	}
	conv := trustConverter(ctx)
	var sum budgetSummary
	within := make([]RoomType, 0, len(rooms))
	over := make([]RoomType, 0, len(rooms))
	notc := make([]RoomType, 0, len(rooms))
	for _, rt := range rooms { // rt is a value copy; the caller's slice is rebuilt, not reordered in place
		switch classifyRoomBudget(roomTypeToModelRoom(rt), capPerNight, effCur, nights, conv) {
		case budgetWithin:
			rt.BudgetStatus = budgetWithin
			sum.within++
			sum.comparable++
			within = append(within, rt)
		case budgetOver:
			rt.BudgetStatus = budgetOver
			sum.over++
			sum.comparable++
			over = append(over, rt)
		default:
			rt.BudgetStatus = budgetNotCompared
			sum.notCompared++
			notc = append(notc, rt)
		}
	}
	ordered := rooms
	if len(rooms) > 0 {
		ordered = make([]RoomType, 0, len(rooms))
		ordered = append(ordered, within...)
		ordered = append(ordered, over...)
		ordered = append(ordered, notc...)
	}
	return ordered, withBudgetWarnings(existingWarnings, sum), budgetNotice(sum, capPerNight, capCurrency)
}

// budgetNotice composes the human-readable sentence for a hotel's room tiering.
// The two cases are distinct and neither fires on an empty or all-within list:
// none-within needs at least one comparable room; cap-not-checked needs a
// non-empty list that is entirely not_compared.
func budgetNotice(sum budgetSummary, capPerNight float64, capCurrency string) string {
	switch {
	case sum.comparable > 0 && sum.within == 0:
		cur := strings.ToUpper(strings.TrimSpace(capCurrency))
		if cur != "" {
			cur = " " + cur
		}
		return fmt.Sprintf("No room could be confirmed within your limit of %s%s/night.", strconv.FormatFloat(capPerNight, 'f', -1, 64), cur)
	case sum.comparable == 0 && sum.notCompared > 0:
		return "The cap could not be checked for these rooms."
	default:
		return ""
	}
}

// withBudgetWarnings recomputes the two budget warnings from the final tiering,
// replacing any stale ones so a re-run never leaves a wrong code behind.
func withBudgetWarnings(existing []string, sum budgetSummary) []string {
	out := make([]string, 0, len(existing)+2)
	for _, w := range existing {
		if w != models.PriceWarningNoRoomWithinBudget && w != models.PriceWarningRoomsNotPriceChecked {
			out = append(out, w)
		}
	}
	if sum.comparable > 0 && sum.within == 0 {
		out = append(out, models.PriceWarningNoRoomWithinBudget)
	}
	if sum.notCompared > 0 {
		out = append(out, models.PriceWarningRoomsNotPriceChecked)
	}
	return out
}
