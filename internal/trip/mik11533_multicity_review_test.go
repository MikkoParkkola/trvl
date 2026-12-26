package trip

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/flights"
	"github.com/MikkoParkkola/trvl/internal/models"
)

// legSearch records one leg search the optimizer made.
type legSearch struct{ leg, date, currency string }

// fakeLegs answers every leg search with fares(leg, date) and records the
// searches; the test's home has no display currency, so the ranking currency
// is EUR.
func fakeLegs(t *testing.T, fares func(leg, date string) ([]models.FlightResult, error)) *[]legSearch {
	t.Helper()
	saved := searchLeg
	t.Cleanup(func() { searchLeg = saved })
	var mu sync.Mutex
	seen := &[]legSearch{}
	searchLeg = func(_ context.Context, from, to, date string, opts flights.SearchOptions) (*models.FlightSearchResult, error) {
		mu.Lock()
		*seen = append(*seen, legSearch{from + "->" + to, date, opts.RankingCurrency})
		mu.Unlock()
		list, err := fares(from+"->"+to, date)
		return &models.FlightSearchResult{Success: err == nil, Count: len(list), Flights: list}, err
	}
	return seen
}

func eur(price float64) []models.FlightResult {
	return []models.FlightResult{{Price: price, Currency: "EUR"}}
}

var withReturn = MultiCityOptions{DepartDate: "2027-07-01", ReturnDate: "2027-07-21"}

// A leg back to the home airport is searched on the return date when one is
// given, a leg from home on the departure date.
func TestMIK11533_MultiCityLegsHomeUseTheReturnDate(t *testing.T) {
	seen := fakeLegs(t, func(string, string) ([]models.FlightResult, error) { return eur(100), nil })
	if _, err := OptimizeMultiCity(t.Context(), "HEL", []string{"BCN", "ROM"}, withReturn); err != nil {
		t.Fatal(err)
	}
	if len(*seen) != 6 {
		t.Fatalf("searches = %v, want the 6 legs between HEL, BCN and ROM", *seen)
	}
	for _, s := range *seen {
		want := "2027-07-11" // between the cities, after 10 of the 20 nights
		if strings.HasSuffix(s.leg, "->HEL") {
			want = withReturn.ReturnDate
		} else if strings.HasPrefix(s.leg, "HEL->") {
			want = withReturn.DepartDate
		}
		if s.date != want {
			t.Errorf("%s searched on %s, want %s", s.leg, s.date, want)
		}
	}
}

// Without a return date the way home is searched on the departure date, and
// each leg of the answer says which date it was priced for.
func TestMIK11533_MultiCitySegmentsSayTheirDate(t *testing.T) {
	fakeLegs(t, func(string, string) ([]models.FlightResult, error) { return eur(100), nil })
	for want, opts := range map[string]MultiCityOptions{`"date":"2027-07-21"`: withReturn, `"date":"2027-07-01"`: {DepartDate: "2027-07-01"}} {
		result, err := OptimizeMultiCity(t.Context(), "HEL", []string{"BCN"}, opts)
		if err != nil || !result.Success || len(result.Segments) != 2 {
			t.Fatalf("result = %+v, %v, want HEL, BCN, HEL priced", result, err)
		}
		back, _ := json.Marshal(result.Segments[1])
		out, _ := json.Marshal(result.Segments[0])
		if !strings.Contains(string(back), want) || !strings.Contains(string(out), `"date":"2027-07-01"`) {
			t.Errorf("segments %s %s, want the way out on 2027-07-01 and home as %s", out, back, want)
		}
	}
}

// Every leg is searched in one ranking currency; a leg whose fare is in
// another currency has no price, so no total adds currencies together.
func TestMIK11533_MultiCityLegsAreInOneCurrency(t *testing.T) {
	seen := fakeLegs(t, func(leg, _ string) ([]models.FlightResult, error) {
		if leg == "HEL->BCN" {
			return []models.FlightResult{{Price: 100, Currency: "USD"}}, nil
		}
		return eur(80), nil
	})
	result, err := OptimizeMultiCity(t.Context(), "HEL", []string{"BCN"}, withReturn)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range *seen {
		if s.currency != "EUR" {
			t.Errorf("%s searched with ranking currency %q, want EUR", s.leg, s.currency)
		}
	}
	if result.Success || !strings.Contains(result.Error, "HEL->BCN") {
		t.Errorf("result = %+v, want no total: HEL->BCN has no fare in EUR", result)
	}
}

// A zero first row does not hide a priced fare after it.
func TestMIK11533_MultiCityZeroFirstRowIsNoPrice(t *testing.T) {
	fakeLegs(t, func(string, string) ([]models.FlightResult, error) {
		return []models.FlightResult{{Price: 0, Currency: "EUR"}, {Price: 90, Currency: "EUR"}}, nil
	})
	result, err := OptimizeMultiCity(t.Context(), "HEL", []string{"BCN"}, withReturn)
	if err != nil || !result.Success || result.TotalCost != 180 || result.Currency != "EUR" {
		t.Errorf("result = %+v, %v, want 180 EUR from the two 90 fares", result, err)
	}
}

// A failed result carries no cost fields; a priced one keeps a zero saving.
func TestMIK11533_MultiCityFailedResultHasNoCostFields(t *testing.T) {
	fakeLegs(t, func(string, string) ([]models.FlightResult, error) { return nil, errors.New("refused") })
	result, err := OptimizeMultiCity(t.Context(), "HEL", []string{"BCN"}, withReturn)
	if err != nil {
		t.Fatal(err)
	}
	failed, _ := json.Marshal(result)
	for _, key := range []string{"total_cost", "worst_cost", "savings", "currency", "segments"} {
		if strings.Contains(string(failed), `"`+key+`"`) {
			t.Errorf("failed result %s carries %q", failed, key)
		}
	}
	fakeLegs(t, func(string, string) ([]models.FlightResult, error) { return eur(1), nil })
	result, _ = OptimizeMultiCity(t.Context(), "HEL", []string{"BCN"}, withReturn)
	priced, _ := json.Marshal(result)
	if !strings.Contains(string(priced), `"savings":0`) || !strings.Contains(string(priced), `"total_cost":2`) {
		t.Errorf("priced result %s, want total_cost 2 and savings 0", priced)
	}
}

// The home airport in the visit list is refused before any search.
func TestMIK11533_MultiCityRefusesHomeInTheVisitList(t *testing.T) {
	seen := fakeLegs(t, func(string, string) ([]models.FlightResult, error) { return eur(100), nil })
	_, err := OptimizeMultiCity(context.Background(), "HEL", []string{"BCN", "hel"}, withReturn)
	if err == nil || !strings.Contains(err.Error(), "HEL") || !strings.Contains(err.Error(), "home") {
		t.Errorf("err = %v, want a refusal naming HEL as the home airport", err)
	}
	if len(*seen) != 0 {
		t.Errorf("searched %v before refusing", *seen)
	}
}
