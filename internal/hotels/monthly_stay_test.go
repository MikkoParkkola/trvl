package hotels

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/MikkoParkkola/trvl/internal/models"
)

// #802: a hotel list for a stay of a calendar month or more (StayAuto) keeps
// monthly rentals, priced as monthly rents; shorter stays and every other
// caller (StayNightly) still leave them out.

func monthlyRow(provider string, rent float64) models.HotelResult {
	return models.HotelResult{
		Name: provider + " flat", HotelID: provider, Price: rent, Currency: "EUR",
		PriceBasis: models.PriceBasisMonthly, HeadlineProvider: provider,
		Sources: []models.PriceSource{{Provider: provider, Price: rent, Currency: "EUR", PriceBasis: models.PriceBasisMonthly}},
	}
}

func nightlyRow() models.HotelResult {
	return models.HotelResult{
		Name: "Hotel", HotelID: "h", Price: 100, Currency: "EUR",
		Sources: []models.PriceSource{{Provider: "google_hotels", Price: 100, Currency: "EUR", PriceBasis: models.PriceBasisRoomNightly}},
	}
}

func stayOpts(term StayTerm, in, out string) HotelSearchOptions {
	return HotelSearchOptions{StayTerm: term, CheckIn: in, CheckOut: out, Currency: "EUR"}
}

func TestApplyStayTerm_MonthBoundary(t *testing.T) {
	cases := []struct {
		name, in, out string
		keep          bool
	}{
		{"one day short of a month", "2027-03-01", "2027-03-31", false},
		{"exactly one calendar month", "2027-03-01", "2027-04-01", true},
		{"Jan 31 to Feb 28 is a calendar month", "2027-01-31", "2027-02-28", true},
		{"Jan 31 to Feb 27 is not", "2027-01-31", "2027-02-27", false},
		{"two nights", "2027-03-01", "2027-03-03", false},
		{"bad dates fail closed", "x", "y", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			kept, omitted := applyStayTerm([]models.HotelResult{nightlyRow(), monthlyRow("wunderflats", 1200)}, stayOpts(StayAuto, c.in, c.out))
			if c.keep && (len(kept) != 2 || omitted != 0) {
				t.Fatalf("want monthly row kept, got kept=%d omitted=%d", len(kept), omitted)
			}
			if !c.keep && (len(kept) != 1 || omitted != 1) {
				t.Fatalf("want monthly row omitted and counted, got kept=%d omitted=%d", len(kept), omitted)
			}
		})
	}
}

// Trip cost, watches and the other nightly callers multiply price by nights:
// they must never see a monthly rent, however long the stay.
func TestApplyStayTerm_NightlyCallerNeverGetsMonthlyRows(t *testing.T) {
	kept, omitted := applyStayTerm([]models.HotelResult{nightlyRow(), monthlyRow("blueground", 3000)}, stayOpts(StayNightly, "2027-03-01", "2027-06-01"))
	if len(kept) != 1 || omitted != 1 || kept[0].PriceBasis == models.PriceBasisMonthly {
		t.Fatalf("StayNightly must drop monthly rows, got kept=%d omitted=%d", len(kept), omitted)
	}
}

func TestApplyStayTerm_KeptRowKeepsMonthlyRent(t *testing.T) {
	kept, _ := applyStayTerm([]models.HotelResult{monthlyRow("wunderflats", 1200)}, stayOpts(StayAuto, "2027-03-01", "2027-05-01"))
	if len(kept) != 1 || kept[0].Price != 1200 || kept[0].PriceBasis != models.PriceBasisMonthly {
		t.Fatalf("monthly row must keep its rent as price with basis monthly, got %+v", kept)
	}
}

func TestApplyStayTerm_MinimumStay(t *testing.T) {
	twoMonths := monthlyRow("housinganywhere", 900)
	twoMonths.MinStayMonths = 2
	sixtyNights := monthlyRow("anyplace", 1500)
	sixtyNights.MinStayNights = 60
	unknown := monthlyRow("uniplaces", 700)

	kept, omitted := applyStayTerm([]models.HotelResult{twoMonths, sixtyNights, unknown}, stayOpts(StayAuto, "2027-03-01", "2027-04-01"))
	if omitted != 2 || len(kept) != 1 || kept[0].HotelID != "uniplaces" {
		t.Fatalf("rows whose minimum exceeds the stay must be omitted and counted, got kept=%v omitted=%d", kept, omitted)
	}
	if !hasWarning(kept[0], models.PriceWarningMinStayUnknown) {
		t.Fatalf("a row with no published minimum must carry %q", models.PriceWarningMinStayUnknown)
	}

	kept, omitted = applyStayTerm([]models.HotelResult{twoMonths, sixtyNights}, stayOpts(StayAuto, "2027-03-01", "2027-05-01"))
	if omitted != 0 || len(kept) != 2 {
		t.Fatalf("a two-month stay meets both minimums, got kept=%d omitted=%d", len(kept), omitted)
	}
	for _, h := range kept {
		if hasWarning(h, models.PriceWarningMinStayUnknown) {
			t.Fatalf("%s has a known minimum, must not be flagged unknown", h.HotelID)
		}
	}
}

// A hotel with a nightly source keeps a nightly headline in a long-stay list,
// even when its monthly source carries the higher trust.
func TestApplyStayTerm_MixedRowStaysNightly(t *testing.T) {
	mixed := nightlyRow()
	mixed.Sources = append(mixed.Sources, models.PriceSource{Provider: "blueground", Price: 2500, Currency: "EUR", PriceBasis: models.PriceBasisMonthly, PriceConfidence: models.PriceConfidenceVerified})
	kept, omitted := applyStayTerm([]models.HotelResult{mixed}, stayOpts(StayAuto, "2027-03-01", "2027-05-01"))
	if omitted != 0 || len(kept) != 1 || len(kept[0].Sources) != 1 || kept[0].Sources[0].PriceBasis == models.PriceBasisMonthly {
		t.Fatalf("mixed row must keep only its nightly sources, got %+v", kept)
	}
}

func TestAnnotateMonthlyRows(t *testing.T) {
	rows := []models.HotelResult{
		monthlyRow("wunderflats", 1200), monthlyRow("blueground", 3650), monthlyRow("landing", 2000),
		monthlyRow("housinganywhere", 900), monthlyRow("uniplaces", 700), monthlyRow("spotahome", 800),
		monthlyRow("flatio", 1000), monthlyRow("anyplace", 1500), nightlyRow(),
	}
	annotateMonthlyRows(rows, stayOpts(StayAuto, "2027-03-01", "2027-05-01"))
	want := map[string]struct {
		billing string
		nightly float64
	}{
		"wunderflats":     {models.MonthlyBillingProratedDaily, 39.45},
		"blueground":      {models.MonthlyBillingProratedDaily, 120},
		"landing":         {models.MonthlyBillingProratedDaily, 65.75},
		"housinganywhere": {models.MonthlyBillingPerListing, 0},
		"uniplaces":       {models.MonthlyBillingPerListing, 0},
		"spotahome":       {models.MonthlyBillingPerListing, 0},
		"flatio":          {models.MonthlyBillingNotStated, 0},
		"anyplace":        {models.MonthlyBillingNotStated, 0},
	}
	for _, h := range rows {
		w, ok := want[h.HotelID]
		if !ok {
			if h.MonthlyBilling != "" || h.NightlyEquivalent != 0 {
				t.Fatalf("nightly row must not be annotated, got %+v", h)
			}
			continue
		}
		if h.MonthlyBilling != w.billing || h.NightlyEquivalent != w.nightly {
			t.Errorf("%s: billing=%q nightly=%v, want %q %v", h.HotelID, h.MonthlyBilling, h.NightlyEquivalent, w.billing, w.nightly)
		}
		if h.Price == 0 || h.PriceBasis != models.PriceBasisMonthly {
			t.Errorf("%s: annotation must not touch the rent", h.HotelID)
		}
		if got := hasWarning(h, models.PriceWarningFirstMonthRent); got != (h.HotelID == "spotahome") {
			t.Errorf("%s: first_month_rent warning = %v", h.HotelID, got)
		}
	}
}

// A per-night cap compares a monthly row by its rent spread over the year, so a
// 150/night cap keeps a 1,200/month flat and drops a 6,000/month one.
func TestFilterMaxPriceReadsMonthlyRentPerNight(t *testing.T) {
	opts := HotelSearchOptions{Currency: "EUR", MaxPrice: 150, CheckIn: "2027-03-01", CheckOut: "2027-05-01"}
	rows := []models.HotelResult{monthlyRow("wunderflats", 1200), monthlyRow("blueground", 6000)}
	rows[0].ComparablePrice, rows[1].ComparablePrice = 1200, 6000
	annotateMonthlyRows(rows, opts)
	kept, _ := filterHotelsCounted(rows, opts)
	if len(kept) != 1 || kept[0].HotelID != "wunderflats" {
		t.Fatalf("want only the 1,200/month flat under a 150/night cap, got %+v", kept)
	}
}

// Where part-months are not prorated, a 32-night stay is billed as two whole
// months: 1,500 x 2 / 32 = 93.75 a night, over a 90 cap; prorated it would be 49.
func TestPerNightKeyBillsWholeMonthsWhenNotProrated(t *testing.T) {
	opts := HotelSearchOptions{Currency: "EUR", MaxPrice: 90, CheckIn: "2027-03-01", CheckOut: "2027-04-02"}
	rows := []models.HotelResult{monthlyRow("uniplaces", 1500)}
	rows[0].ComparablePrice = 1500
	annotateMonthlyRows(rows, opts)
	if got := rows[0].PerNightKey; got != 93.75 {
		t.Fatalf("per-night key = %v, want 93.75", got)
	}
	if kept, _ := filterHotelsCounted(rows, opts); len(kept) != 0 {
		t.Fatal("two billed months over 32 nights exceed a 90/night cap")
	}
}

// The cheapest sort ranks a 1,200/month flat (about 39 a night) ahead of a
// 100/night hotel, while its displayed price stays the monthly rent.
func TestCheapestSortRanksMonthlyRowPerNight(t *testing.T) {
	opts := stayOpts(StayAuto, "2027-03-01", "2027-05-01")
	hotel, flat := nightlyRow(), monthlyRow("wunderflats", 1200)
	hotel.ComparablePrice, flat.ComparablePrice = 100, 1200
	rows := []models.HotelResult{hotel, flat}
	annotateMonthlyRows(rows, opts)
	sortHotels(rows, "cheapest", 0, 0)
	if rows[0].HotelID != "wunderflats" || rows[0].Price != 1200 {
		t.Fatalf("want the flat first with its rent unchanged, got %s at %v", rows[0].HotelID, rows[0].Price)
	}
}

func TestAddCalendarMonthsClampsToMonthEnd(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{"2027-01-31", "2027-02-28"}, {"2028-01-31", "2028-02-29"}, {"2027-03-31", "2027-04-30"}, {"2027-12-15", "2028-01-15"},
	} {
		in, _ := time.Parse("2006-01-02", c.in)
		if got := addCalendarMonths(in, 1).Format("2006-01-02"); got != c.want {
			t.Errorf("%s + 1 month = %s, want %s", c.in, got, c.want)
		}
	}
}

// priceEUR is euros whatever the listing or request currency says, and the
// listing's minimum stay reaches the result (#802).
func TestHousingAnywhereRentIsEUR(t *testing.T) {
	m, ok := mapHAHit(algoliaHit{ObjectID: "1", PriceEUR: 950, Currency: "GBP", MinimumStayMonths: 3}, "USD")
	if !ok || m.Currency != "EUR" || m.Price != 950 || m.MinStayMonths != 3 {
		t.Fatalf("got %v %s min=%d, want 950 EUR min 3", m.Price, m.Currency, m.MinStayMonths)
	}
}

// The query carries no price bounds: a per-night cap must not be applied to a
// monthly rent at the source (#802).
func TestHousingAnywhereQueryHasNoNightlyBounds(t *testing.T) {
	src, err := os.ReadFile("housinganywhere.go")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(src), "opts.MinPrice, opts.MaxPrice") {
		t.Fatal("HousingAnywhere passes per-night bounds to a monthly-rent query")
	}
}

func hasWarning(h models.HotelResult, w string) bool {
	for _, x := range h.PriceWarnings {
		if x == w {
			return true
		}
	}
	return false
}
