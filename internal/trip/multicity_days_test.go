package trip

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/MikkoParkkola/trvl/internal/models"
)

// MIK-11661: every leg of a multi-city trip is priced on the day it is flown.

// routeOf optimises every order of a trip flown on one day, with prices by
// "FROM->TO" and H as home.
func routeOf(t *testing.T, cities []string, prices map[string]float64) *MultiCityResult {
	t.Helper()
	day := time.Date(2027, 7, 1, 0, 0, 0, 0, time.UTC)
	plan, err := newTripPlan("H", cities, day, day, MultiCityOptions{})
	if err != nil {
		t.Fatal(err)
	}
	p := newLegPrices("EUR")
	for leg, price := range prices {
		from, to, _ := strings.Cut(leg, "->")
		p.price[legLookup{from, to, "2027-07-01"}] = price
	}
	p.asked = plan.rankingLookups()
	return p.route(plan, permutations(cities))
}

func datesOf(r *MultiCityResult) []string {
	var dates []string
	for _, s := range r.Segments {
		dates = append(dates, s.Date[5:])
	}
	return dates
}

// Nights belong to a city, whatever its place in the order, and each leg is
// asked once per day it can be flown.
func TestEachLegIsPricedOnItsOwnDay(t *testing.T) {
	cheap := map[string]bool{"HEL->PAR 2027-07-01": true, "PAR->BCN 2027-07-03": true, "BCN->ROM 2027-07-06": true, "ROM->HEL 2027-07-08": true}
	seen := fakeLegs(t, func(leg, date string) ([]models.FlightResult, error) {
		if cheap[leg+" "+date] {
			return eur(10), nil
		}
		return eur(100), nil
	})
	r, err := OptimizeMultiCity(t.Context(), "HEL", []string{"BCN", "ROM", "PAR"},
		MultiCityOptions{DepartDate: "2027-07-01", ReturnDate: "2027-07-08", Nights: []int{3, 2, 2}})
	if err != nil || !r.Success {
		t.Fatalf("%+v, %v", r, err)
	}
	if !slices.Equal(r.OptimalOrder, []string{"PAR", "BCN", "ROM"}) || r.TotalCost != 40 {
		t.Errorf("order %v at %v, want the order that is cheap on its own days", r.OptimalOrder, r.TotalCost)
	}
	if want := []string{"07-01", "07-03", "07-06", "07-08"}; !slices.Equal(datesOf(r), want) {
		t.Errorf("legs on %v, want %v", datesOf(r), want)
	}
	if len(r.Notes) != 0 {
		t.Errorf("notes %q on a trip with every order priced and the nights given", r.Notes)
	}
	asked := map[legSearch]bool{}
	for _, s := range *seen {
		if asked[s] {
			t.Errorf("%v searched twice", s)
		}
		asked[s] = true
	}
	if len(*seen) > maxExactLookups {
		t.Errorf("%d searches, want at most %d", len(*seen), maxExactLookups)
	}
}

// Nights alone set the day home; dates alone spread the nights, and say so.
func TestNightsAndDatesFillEachOtherIn(t *testing.T) {
	fakeLegs(t, func(string, string) ([]models.FlightResult, error) { return eur(100), nil })
	for _, tc := range []struct {
		opts MultiCityOptions
		want []string
		note string
	}{
		{MultiCityOptions{DepartDate: "2027-07-01", Nights: []int{4, 3}}, []string{"07-01", "07-05", "07-08"}, ""},
		{MultiCityOptions{DepartDate: "2027-07-01", ReturnDate: "2027-07-08"}, []string{"07-01", "07-05", "07-08"}, "Nights spread evenly: 4 in BCN, 3 in ROM."},
		{MultiCityOptions{DepartDate: "2027-07-01"}, []string{"07-01", "07-01", "07-01"}, "Every flight is priced on 2027-07-01."},
	} {
		r, err := OptimizeMultiCity(t.Context(), "HEL", []string{"BCN", "ROM"}, tc.opts)
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(datesOf(r), tc.want) {
			t.Errorf("%+v: legs on %v, want %v", tc.opts, datesOf(r), tc.want)
		}
		if got := strings.Join(r.Notes, " "); !strings.HasPrefix(got, tc.note) || (tc.note == "") != (got == "") {
			t.Errorf("%+v: notes %q, want %q", tc.opts, got, tc.note)
		}
	}
}

func TestWrongNightsAreRefusedBeforeAnySearch(t *testing.T) {
	seen := fakeLegs(t, func(string, string) ([]models.FlightResult, error) { return eur(100), nil })
	for want, nights := range map[string][]int{
		"one number for each of the 3 cities": {3, 2},
		"add up to 8, but there are 7 nights": {3, 3, 2},
		"nights in ROM cannot be -1":          {5, -1, 3},
	} {
		_, err := OptimizeMultiCity(t.Context(), "HEL", []string{"BCN", "ROM", "PAR"},
			MultiCityOptions{DepartDate: "2027-07-01", ReturnDate: "2027-07-08", Nights: nights})
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("nights %v: error %v, want %q", nights, err, want)
		}
	}
	if len(*seen) != 0 {
		t.Errorf("%d searches for trips that cannot be", len(*seen))
	}
}

// Four cities: the orders are ranked on one search per pair, the best three
// are priced on their own days, and the winner is the one cheap on those days.
func TestALongTripPricesItsBestOrdersOnTheirDays(t *testing.T) {
	order := func(stops string) []string { return strings.Split(stops, " ") }
	opts := MultiCityOptions{DepartDate: "2027-07-01", ReturnDate: "2027-07-13", Nights: []int{2, 3, 5, 2}}
	cities := order("BCN ROM PAR VIE")
	day := time.Date(2027, 7, 1, 0, 0, 0, 0, time.UTC)
	plan, err := newTripPlan("HEL", cities, day, day.AddDate(0, 0, 12), opts)
	if err != nil {
		t.Fatal(err)
	}
	// The three orders rank in this order, by their first leg; the flights
	// between the cities make the last one the cheapest on its own days.
	price := map[legLookup]float64{}
	for i, stops := range []string{"BCN ROM PAR VIE", "ROM PAR VIE BCN", "PAR VIE BCN ROM"} {
		for _, l := range plan.legs(order(stops)) {
			switch {
			case l.from == "HEL":
				price[l] = float64(10 + i)
			case l.to == "HEL":
				price[l] = 10
			default:
				price[plan.onRankingDay(l)] = 10
				price[l] = float64(40 - 10*i)
			}
		}
	}
	seen := fakeLegs(t, func(leg, date string) ([]models.FlightResult, error) {
		from, to, _ := strings.Cut(leg, "->")
		if p := price[legLookup{from, to, date}]; p > 0 {
			return eur(p), nil
		}
		return eur(100), nil
	})
	r, err := OptimizeMultiCity(t.Context(), "HEL", cities, opts)
	if err != nil || !r.Success {
		t.Fatalf("%+v, %v", r, err)
	}
	if !slices.Equal(r.OptimalOrder, order("PAR VIE BCN ROM")) || r.Permutations != 3 {
		t.Errorf("order %v of %d, want PAR VIE BCN ROM of 3", r.OptimalOrder, r.Permutations)
	}
	if want := []string{"07-01", "07-06", "07-08", "07-10", "07-13"}; !slices.Equal(datesOf(r), want) {
		t.Errorf("legs on %v, want %v", datesOf(r), want)
	}
	if len(r.Notes) != 1 || !strings.HasPrefix(r.Notes[0], "Best of the orders priced on their real days: 3 of 24.") {
		t.Errorf("notes %q, want the best of 3 said", r.Notes)
	}
	if limit := 20 + 3*3; len(*seen) > limit {
		t.Errorf("%d searches, want at most %d", len(*seen), limit)
	}
}

// A leg without a fare says on which day it has none.
func TestAnUnpricedLegNamesItsDay(t *testing.T) {
	fakeLegs(t, func(leg, _ string) ([]models.FlightResult, error) {
		if leg == "BCN->ROM" {
			return nil, nil
		}
		return eur(100), nil
	})
	r, err := OptimizeMultiCity(t.Context(), "HEL", []string{"BCN", "ROM"}, withReturn)
	if err != nil || !r.Success {
		t.Fatalf("%+v, %v", r, err)
	}
	if want := []string{"BCN->ROM on 2027-07-11 (no fare found)"}; !slices.Equal(r.UnpricedLegs, want) {
		t.Errorf("unpriced %q, want %q", r.UnpricedLegs, want)
	}
}
