package optimizer

import (
	"context"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/baggage"
	"github.com/MikkoParkkola/trvl/internal/models"
)

// flexBagResult ranks the direct booking on the user's own day (Ryanair, 100)
// against one other day of the date search.
func flexBagResult(t *testing.T, in OptimizeInput, day models.DatePriceResult) (*OptimizeResult, BookingOption) {
	t.Helper()
	day.Date, day.Currency = "2027-03-09", "EUR"
	stubFlexCalendar(t, &models.DateSearchResult{Success: true, Count: 1, Dates: []models.DatePriceResult{day}})
	in.Origin, in.Destination, in.DepartDate, in.FlexDays = "HEL", "BCN", "2027-03-10", 3
	in.Currency, in.MaxResults = "EUR", 5
	flex := flexCandidate(day.Date)
	flex.strategy = "Fly another day"
	direct := &candidate{origin: "HEL", dest: "BCN", departDate: in.DepartDate, strategy: baselineStrategy, searched: true,
		flights: []models.FlightResult{{Price: 200, Currency: "EUR", Legs: []models.FlightLeg{{AirlineCode: "FR"}}}}}
	var used atomic.Int64
	resolveFlexDatesViaCalendar(t.Context(), []*candidate{flex}, in, &used, 15)
	if used.Load() != 7 {
		t.Errorf("%d lookups, want 7", used.Load())
	}
	for _, c := range []*candidate{direct, flex} {
		priceCandidate(t.Context(), c, in)
	}
	res := rankCandidates([]*candidate{direct, flex}, in)
	for _, o := range res.Options {
		if strings.HasPrefix(o.Strategy, "Fly another day") {
			return res, o
		}
	}
	t.Fatalf("other day missing: %+v", res)
	return nil, BookingOption{}
}

// Old behaviour caught: the other day had no airline, so its bag fee was
// missing and it looked cheaper by that fee.
func TestFlexBag_KnownAirlineGetsItsFee(t *testing.T) {
	for guests := 1; guests <= 2; guests++ {
		in := OptimizeInput{Guests: guests, NeedCheckedBag: true}
		res, o := flexBagResult(t, in, models.DatePriceResult{Price: 200, Airline: "Ryanair", AirlineCode: "FR"})
		if o.BagCost <= 0 || o.BagCost != res.Baseline.BagCost || o.SavingsVsBaseline != 0 || o.Strategy != "Fly another day"+bagFeeEstimated {
			t.Errorf("%d guests: %+v, want the direct booking's bag fee %v and no saving", guests, o, res.Baseline.BagCost)
		}
		if o.Legs[0].Airline != "Ryanair" {
			t.Errorf("airline %q, want Ryanair", o.Legs[0].Airline)
		}
	}
}

func TestFlexBag_UnknownAirlineSaysSoAndRanksWithTheHighestFee(t *testing.T) {
	in := OptimizeInput{Guests: 1, NeedCheckedBag: true}
	for price, wantFirst := range map[float64]bool{205: false, 100: true} {
		res, o := flexBagResult(t, in, models.DatePriceResult{Price: price, Airline: "Some Air"})
		if !strings.Contains(o.Strategy, "bag fee not included") || o.AllInCost != price {
			t.Errorf("%v: %+v, want the bare fare and a note", price, o)
		}
		if (o.Rank == 1) != wantFirst || (o.SavingsVsBaseline > 0) != wantFirst {
			t.Errorf("%v: rank %d, saves %v; want first %v", price, o.Rank, o.SavingsVsBaseline, wantFirst)
		}
		if most := res.Baseline.AllInCost - price; o.SavingsVsBaseline >= most {
			t.Errorf("%v: saves %v, want less than %v because a fee is missing", price, o.SavingsVsBaseline, most)
		}
	}
}

func TestFlexBag_NoBagChangesNothing(t *testing.T) {
	res, o := flexBagResult(t, OptimizeInput{Guests: 1, CarryOnOnly: true}, models.DatePriceResult{Price: 195, Airline: "Some Air"})
	if o.Rank != 1 || o.SavingsVsBaseline != 5 || o.Strategy != "Fly another day" || res.Baseline.BagCost != 0 {
		t.Errorf("%+v, want the plain fare first, saving 5", o)
	}
}

// The direct booking's own bag fee is the unknown one: an option with every
// fee in it can rank first, and only a certain difference is shown.
func TestFlexBag_UnknownBaselineShowsOnlyACertainDifference(t *testing.T) {
	in := OptimizeInput{Guests: 1, NeedCheckedBag: true, Currency: "EUR", MaxResults: 5}
	fare := func(strategy, airline string, price float64) *candidate {
		c := &candidate{origin: "HEL", dest: "BCN", strategy: strategy, searched: true,
			flights: []models.FlightResult{{Price: price, Currency: "EUR", Legs: []models.FlightLeg{{AirlineCode: airline}}}}}
		priceCandidate(t.Context(), c, in)
		return c
	}
	const other = "Fly another day"
	for _, c := range []struct {
		price, saves float64
		first        bool
	}{
		{190, 10, true},    // cheaper even if the direct booking's bag were free
		{220, 0, true},     // cheaper or dearer, depending on the unknown fee
		{400, -130, false}, // dearer even with the highest known fee, 70
	} {
		res := rankCandidates([]*candidate{fare(baselineStrategy, "", 200), fare(other, "QR", c.price)}, in)
		if len(res.Options) != 2 {
			t.Fatalf("%v: %d options, want both", c.price, len(res.Options))
		}
		for _, o := range res.Options {
			if o.Strategy == other && (o.SavingsVsBaseline != c.saves || (o.Rank == 1) != c.first) {
				t.Errorf("%v: %+v, want saving %v, first %v", c.price, o, c.saves, c.first)
			}
		}
	}
	// Both unknown: the fares are compared, and both options say so.
	res := rankCandidates([]*candidate{fare(baselineStrategy, "", 200), fare(other, "", 190)}, in)
	if o := res.Options[0]; o.SavingsVsBaseline != 10 || o.Strategy != other+bagFeeUnknown || res.Baseline.Strategy != baselineStrategy+bagFeeUnknown {
		t.Errorf("both unknown: %+v against %+v, want a saving of 10 and both notes", o, res.Baseline)
	}
}

// A dearer fare that includes the bags beats a cheaper one that does not, and a
// fee that is only typical says so.
func TestPriceCandidate_CountsTheBagsOfEachFare(t *testing.T) {
	yes, no, none, one := true, false, 0, 1
	fare := func(price float64, cabin *bool, checked *int) models.FlightResult {
		return models.FlightResult{Price: price, Currency: "EUR", CarryOnIncluded: cabin, CheckedBagsIncluded: checked,
			Legs: []models.FlightLeg{{AirlineCode: "LH"}}}
	}
	in := OptimizeInput{Guests: 1, NeedCheckedBag: true, Currency: "EUR"}
	for _, tc := range []struct {
		dearer, base, allIn float64
		strategy            string
	}{
		{130, 130, 130, "Fly"},
		{170, 100, 155, "Fly" + bagFeeEstimated},
	} {
		c := &candidate{origin: "HEL", dest: "BCN", strategy: "Fly", searched: true,
			flights: []models.FlightResult{fare(100, &no, &none), fare(tc.dearer, &yes, &one)}}
		priceCandidate(t.Context(), c, in)
		if c.baseCost != tc.base || c.allInCost != tc.allIn || c.strategy != tc.strategy {
			t.Errorf("with a %v fare: base %v, all-in %v, %q; want %v, %v, %q", tc.dearer, c.baseCost, c.allInCost, c.strategy, tc.base, tc.allIn, tc.strategy)
		}
	}
}

// The flight an option shows is the one its total was made from, also when a
// cheaper fare lost to it because of its bags.
func TestPriceCandidate_ShowsTheFlightItPriced(t *testing.T) {
	flight := func(price float64, code string) models.FlightResult {
		return models.FlightResult{Price: price, Currency: "EUR", Legs: []models.FlightLeg{{AirlineCode: code, Airline: code}}}
	}
	in := OptimizeInput{Guests: 1, NeedCheckedBag: true, Currency: "EUR", MaxResults: 5}
	for _, tc := range []struct {
		name, cheap string
	}{
		{"a typical fee", "LH"},
		{"a fee that is not known", "SN"},
	} {
		c := &candidate{origin: "HEL", dest: "DOH", strategy: "Fly", searched: true,
			flights: []models.FlightResult{flight(100, tc.cheap), flight(130, "QR")}}
		priceCandidate(t.Context(), c, in)
		o := candidateToOption(c, 1, in)
		if len(o.Legs) != 1 || o.Legs[0].Airline != "QR" || o.Legs[0].Price != 130 || o.AllInCost != 130 || o.Strategy != "Fly" {
			t.Errorf("%s: %+v, want the Qatar flight at 130", tc.name, o)
		}
	}
}

// An airline without rules counts with the highest known fee, given the cabin
// bag its fare states, and never as free when that fee has no exchange rate.
func TestPriceCandidate_UnknownFeeOfAFare(t *testing.T) {
	yes, no := true, false
	flight := func(price float64, code string, cabin *bool) models.FlightResult {
		return models.FlightResult{Price: price, Currency: "EUR", CarryOnIncluded: cabin, Legs: []models.FlightLeg{{AirlineCode: code}}}
	}
	price := func(fares ...models.FlightResult) *candidate {
		c := &candidate{origin: "HEL", dest: "DOH", strategy: "Fly", searched: true, flights: fares}
		priceCandidate(t.Context(), c, OptimizeInput{Guests: 1, NeedCheckedBag: true, Currency: "EUR"})
		return c
	}
	with, without := price(flight(100, "SN", &yes)).unknownBagFee, price(flight(100, "SN", &no)).unknownBagFee
	if without-with != 15 {
		t.Errorf("unknown fee %v with a cabin bag, %v without; want 15 less", with, without)
	}

	saved := allInCostIn
	t.Cleanup(func() { allInCostIn = saved })
	allInCostIn = func(ctx context.Context, p float64, cur, airline string, bags baggage.FareBags, checked, carryOn bool, ff []baggage.FFStatus, party int) (float64, string, bool) {
		allIn, note, ok := saved(ctx, p, cur, airline, bags, checked, carryOn, ff, party)
		return allIn, note, ok && allIn == p // no rate for any fee
	}
	if c := price(flight(100, "SN", nil), flight(130, "QR", nil)); c.baseCost != 130 {
		t.Errorf("base %v, want the 130 fare with a full price", c.baseCost)
	}
}

// A note about bags does not hide the direct booking from the comparison, and an
// airline whose free bag could not be confirmed is named as such.
func TestRankCandidates_BagNotesKeepTheBaseline(t *testing.T) {
	in := OptimizeInput{Guests: 1, NeedCheckedBag: true, Currency: "EUR", MaxResults: 5}
	for airline, note := range map[string]string{"LH": bagFeeEstimated, "TK": bagUnconfirmed} {
		fare := func(strategy, code string, price float64) *candidate {
			c := &candidate{origin: "HEL", dest: "BCN", strategy: strategy, searched: true,
				flights: []models.FlightResult{{Price: price, Currency: "EUR", Legs: []models.FlightLeg{{AirlineCode: code}}}}}
			priceCandidate(t.Context(), c, in)
			return c
		}
		res := rankCandidates([]*candidate{fare("Fly another day", "QR", 100), fare(baselineStrategy, airline, 200)}, in)
		if res.Baseline == nil || res.Baseline.Strategy != baselineStrategy+note {
			t.Errorf("%s: baseline %+v, want %q", airline, res.Baseline, baselineStrategy+note)
		}
	}
}

// A fare whose bag fee cannot be converted has no full price, so it does not
// beat one that has.
func TestPriceCandidate_UnpricedBagDoesNotWin(t *testing.T) {
	saved := allInCostIn
	t.Cleanup(func() { allInCostIn = saved })
	allInCostIn = func(_ context.Context, price float64, _, airline string, _ baggage.FareBags, _, _ bool, _ []baggage.FFStatus, _ int) (float64, string, bool) {
		return price, "", airline != "LH"
	}
	flight := func(price float64, airline string) models.FlightResult {
		return models.FlightResult{Price: price, Currency: "EUR", Legs: []models.FlightLeg{{AirlineCode: airline}}}
	}
	for _, fares := range [][]models.FlightResult{
		{flight(100, "LH"), flight(130, "QR")},
		{flight(130, "QR"), flight(100, "LH")},
	} {
		c := &candidate{origin: "HEL", dest: "BCN", strategy: "Fly", searched: true, flights: fares}
		priceCandidate(t.Context(), c, OptimizeInput{Guests: 1, NeedCheckedBag: true, Currency: "EUR"})
		if c.baseCost != 130 || c.strategy != "Fly" {
			t.Errorf("base %v, %q; want the 130 fare with a full price", c.baseCost, c.strategy)
		}
	}
}
