package hotels

import (
	"math"
	"time"

	"github.com/MikkoParkkola/trvl/internal/models"
)

// ApplySharedHotelPolicy applies the post-search preference chain that BOTH the
// CLI (cmd/trvl/hotels) and the MCP surface (mcp/tools_hotels, and by reuse
// tools_accommodations) must run IDENTICALLY. It is the single source of truth
// for that chain so the two surfaces cannot drift.
//
// This was extracted (trvl #452 follow-up, the hotels analogue of
// flights.ApplySharedFlightPolicy) because the surfaces had already diverged:
// the adults-only exclusion below lived only in the CLI, so the MCP surface
// returned adults-only properties to a party that included children — the same
// class of CLI/MCP parity bug behind the #452 MaxPrice truncation. One
// implementation cannot drift.
//
// childrenPresent: pass true when the party includes children (CLI: children>0;
// MCP: len(opts.ChildrenAges)>0). When true, properties flagged AdultsOnly are
// removed and Count is kept consistent with the filtered set. Returns the number
// of properties hidden so callers can surface a transparency note (the CLI does;
// the MCP surface reflects it in the structured Count).
func ApplySharedHotelPolicy(result *models.HotelSearchResult, childrenPresent bool) (hidden int) {
	if result == nil {
		return 0
	}
	if childrenPresent {
		result.Hotels, hidden = excludeAdultsOnly(result.Hotels)
		result.Count = len(result.Hotels)
	}
	return hidden
}

// excludeAdultsOnly returns the hotels with every adults-only property removed,
// plus the count removed. The input slice is not mutated.
func excludeAdultsOnly(in []models.HotelResult) (kept []models.HotelResult, hidden int) {
	kept = make([]models.HotelResult, 0, len(in))
	for _, h := range in {
		if h.AdultsOnly {
			hidden++
			continue
		}
		kept = append(kept, h)
	}
	return kept, hidden
}

// nightlyOnly is the nightly stay term, applied by the core search before
// pricing. It leaves out hotels whose only price is a monthly rent (a monthly
// rent shown as a night's price is off by about thirty times) and strips the
// monthly sources from hotels that also have a nightly one, so a monthly rent
// never competes for the headline, savings or cheapest_source. It returns the
// kept hotels and how many were left out. The input slice is not mutated.
func nightlyOnly(in []models.HotelResult) ([]models.HotelResult, int) {
	kept := make([]models.HotelResult, 0, len(in))
	omitted := 0
	for _, h := range in {
		if monthlyOnly(h) {
			omitted++
			continue
		}
		var sources []models.PriceSource
		for _, src := range h.Sources {
			if src.PriceBasis != models.PriceBasisMonthly {
				sources = append(sources, src)
				continue
			}
			// The rental's page is not a nightly booking link; finalize or the
			// fallback search link supplies one.
			if src.BookingURL != "" && h.BookingURL == src.BookingURL {
				h.BookingURL = ""
			}
		}
		if len(sources) != len(h.Sources) {
			h.Sources = sources
			if h.PriceBasis == models.PriceBasisMonthly {
				h.PriceBasis = "" // finalize takes the basis from the headline source
			}
		}
		kept = append(kept, h)
	}
	return kept, omitted
}

func monthlyOnly(h models.HotelResult) bool {
	if len(h.Sources) == 0 {
		return h.PriceBasis == models.PriceBasisMonthly
	}
	for _, s := range h.Sources {
		if s.PriceBasis != models.PriceBasisMonthly {
			return false
		}
	}
	return true
}

// StayTerm says which prices a hotel search returns.
type StayTerm int

const (
	// StayNightly is the default: nightly prices only. Results whose only
	// price is a monthly rent are left out and counted in MonthlyOmitted, so
	// no caller shows or multiplies a monthly rent as a night's price.
	StayNightly StayTerm = iota
	// StayIncludeMonthly also returns monthly rentals, labelled with the
	// monthly price basis, whatever the stay length. Only the long-stay
	// accommodation search uses it.
	StayIncludeMonthly
	// StayAuto is for hotel lists (trvl hotels, search_hotels): nightly, but a
	// stay of a calendar month or more also keeps monthly rentals whose own
	// minimum stay fits (#802). Callers that multiply a price by nights must
	// not use it.
	StayAuto
)

// applyStayTerm applies the stay term to merged results and returns the kept
// hotels plus how many monthly rentals were left out.
func applyStayTerm(in []models.HotelResult, opts HotelSearchOptions) ([]models.HotelResult, int) {
	switch opts.StayTerm {
	case StayIncludeMonthly:
		return in, 0
	case StayAuto:
		if ci, co, ok := stayDates(opts); ok && !co.Before(addCalendarMonths(ci, 1)) {
			return longStay(in, ci, co)
		}
	}
	// Fail closed: any other term is nightly.
	return nightlyOnly(in)
}

// longStay keeps monthly-only rentals whose minimum stay fits; rows with a
// nightly source keep only their nightly sources, as for a short stay.
func longStay(in []models.HotelResult, ci, co time.Time) ([]models.HotelResult, int) {
	kept := make([]models.HotelResult, 0, len(in))
	omitted := 0
	for _, h := range in {
		if !monthlyOnly(h) {
			if k, _ := nightlyOnly([]models.HotelResult{h}); len(k) == 1 {
				kept = append(kept, k[0])
			}
			continue
		}
		nights := int(co.Sub(ci).Hours() / 24)
		if (h.MinStayMonths > 0 && co.Before(addCalendarMonths(ci, h.MinStayMonths))) ||
			(h.MinStayNights > 0 && nights < h.MinStayNights) {
			omitted++
			continue
		}
		if h.MinStayMonths == 0 && h.MinStayNights == 0 {
			h.PriceWarnings = appendUnique(h.PriceWarnings, models.PriceWarningMinStayUnknown)
		}
		kept = append(kept, h)
	}
	return kept, omitted
}

func stayDates(opts HotelSearchOptions) (ci, co time.Time, ok bool) {
	ci, err1 := time.Parse("2006-01-02", opts.CheckIn)
	co, err2 := time.Parse("2006-01-02", opts.CheckOut)
	return ci, co, err1 == nil && err2 == nil && co.After(ci)
}

// addCalendarMonths adds n months, clamping to the last day of the target
// month: Jan 31 + 1 month is Feb 28 (29), not Go's Mar 3.
func addCalendarMonths(t time.Time, n int) time.Time {
	first := time.Date(t.Year(), t.Month()+time.Month(n), 1, 0, 0, 0, 0, t.Location())
	last := first.AddDate(0, 1, -1).Day()
	day := t.Day()
	if day > last {
		day = last
	}
	return time.Date(first.Year(), first.Month(), day, 0, 0, 0, 0, t.Location())
}

// monthlyBilling is each monthly provider's part-month rule, from its own
// terms (checked 2026-12-04): Wunderflats help 75000054568, Blueground stay
// agreements (1/30 per day), Landing lease; HousingAnywhere, Uniplaces and
// Spotahome let each listing pick daily, fortnightly/half-month or full-month
// billing; Flatio and Anyplace publish no rule.
var monthlyBilling = map[string]string{
	"wunderflats":     models.MonthlyBillingProratedDaily,
	"blueground":      models.MonthlyBillingProratedDaily,
	"landing":         models.MonthlyBillingProratedDaily,
	"housinganywhere": models.MonthlyBillingPerListing,
	"uniplaces":       models.MonthlyBillingPerListing,
	"spotahome":       models.MonthlyBillingPerListing,
}

// annotateMonthlyRows labels every monthly-only row with its billing rule,
// a nightly equivalent where part-months are prorated by day, and the
// per-night key the price filter and sort read. The rent in Price is never
// changed. Run after each FinalizeHotelPriceTrust, which resets the headline.
func annotateMonthlyRows(hotels []models.HotelResult, opts HotelSearchOptions) {
	for i := range hotels {
		h := &hotels[i]
		h.PerNightKey = 0
		if h.PriceBasis != models.PriceBasisMonthly || h.Price <= 0 {
			continue
		}
		h.MonthlyBilling = monthlyBilling[h.HeadlineProvider]
		if h.MonthlyBilling == "" {
			h.MonthlyBilling = models.MonthlyBillingNotStated
		}
		h.NightlyEquivalent = 0
		if h.MonthlyBilling == models.MonthlyBillingProratedDaily {
			h.NightlyEquivalent = math.Round(h.Price*12/365*100) / 100
		}
		if h.HeadlineProvider == "spotahome" {
			h.PriceWarnings = appendUnique(h.PriceWarnings, models.PriceWarningFirstMonthRent)
		}
		h.PerNightKey = perNightKey(*h, opts)
	}
}

// perNightKey spreads a monthly rent over the stay: by day (rent x 12 / 365)
// where the provider prorates, otherwise as the whole months billed for the
// stay divided by its nights. It reads the converted price when there is one.
func perNightKey(h models.HotelResult, opts HotelSearchOptions) float64 {
	p := h.ComparablePrice
	if p <= 0 {
		p = h.Price
	}
	ci, co, ok := stayDates(opts)
	if h.MonthlyBilling == models.MonthlyBillingProratedDaily || !ok {
		return p * 12 / 365
	}
	months := 1
	for co.After(addCalendarMonths(ci, months)) {
		months++
	}
	return p * float64(months) / (co.Sub(ci).Hours() / 24)
}

func appendUnique(list []string, s string) []string {
	for _, x := range list {
		if x == s {
			return list
		}
	}
	return append(list, s)
}
