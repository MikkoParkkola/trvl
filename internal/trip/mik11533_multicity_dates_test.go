package trip

import (
	"strings"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/models"
)

// A return date before the departure date, or a date that is not one, is
// refused before any search.
func TestMIK11533_MultiCityRefusesImpossibleDates(t *testing.T) {
	seen := fakeLegs(t, func(string, string) ([]models.FlightResult, error) { return eur(100), nil })
	for _, opts := range []MultiCityOptions{
		{DepartDate: "2027-07-21", ReturnDate: "2027-07-01"},
		{DepartDate: "2027-07-01", ReturnDate: "{return_date}"},
		{DepartDate: "next week"},
	} {
		if _, err := OptimizeMultiCity(t.Context(), "HEL", []string{"BCN"}, opts); err == nil {
			t.Errorf("%+v: no error, want the dates refused", opts)
		}
	}
	if len(*seen) != 0 {
		t.Errorf("searched %v before refusing", *seen)
	}
	if _, err := OptimizeMultiCity(t.Context(), "HEL", []string{"BCN"}, MultiCityOptions{DepartDate: "2027-07-01", ReturnDate: "2027-07-01"}); err != nil {
		t.Errorf("same-day return refused: %v", err)
	}
}

// A currency the caller names is the one every leg is searched and priced in.
func TestMIK11533_MultiCityCurrencyIsTheRankingCurrency(t *testing.T) {
	seen := fakeLegs(t, func(string, string) ([]models.FlightResult, error) {
		return []models.FlightResult{{Price: 70, Currency: "USD"}}, nil
	})
	result, err := OptimizeMultiCity(t.Context(), "HEL", []string{"BCN"}, MultiCityOptions{DepartDate: "2027-07-01", Currency: "usd"})
	if err != nil || !result.Success || result.Currency != "USD" || result.TotalCost != 140 {
		t.Fatalf("result = %+v, %v, want 140 USD", result, err)
	}
	for _, s := range *seen {
		if !strings.EqualFold(s.currency, "USD") {
			t.Errorf("%s searched in %q, want USD", s.leg, s.currency)
		}
	}
}
