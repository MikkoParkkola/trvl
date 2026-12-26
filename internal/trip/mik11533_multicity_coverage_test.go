package trip

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/models"
)

// A leg with no price says why: its search failed, its fares were in another
// currency, or it found none.
func TestMIK11533_MultiCityUnpricedLegSaysWhy(t *testing.T) {
	for _, c := range []struct {
		fares []models.FlightResult
		err   error
		want  string
	}{
		{nil, errors.New("refused"), "HEL->BCN (search failed)"},
		{[]models.FlightResult{{Price: 70, Currency: "USD"}}, nil, "HEL->BCN (not comparable: no exchange rate to EUR)"},
		{[]models.FlightResult{{Price: 70}}, nil, "HEL->BCN (not comparable: no currency)"},
		{nil, nil, "HEL->BCN (no fare found)"},
	} {
		fakeLegs(t, func(leg, _ string) ([]models.FlightResult, error) {
			if leg == "HEL->BCN" {
				return c.fares, c.err
			}
			return eur(80), nil
		})
		result, err := OptimizeMultiCity(t.Context(), "HEL", []string{"BCN"}, withReturn)
		if err != nil || result.Success || !strings.Contains(result.Error, c.want) {
			t.Errorf("result = %+v, %v, want an error naming %q", result, err, c.want)
		}
	}
}

// When some orders could not be priced, the route found is the best among the
// priced ones, and the answer lists the legs without a price.
func TestMIK11533_MultiCityPartialCoverageIsSaid(t *testing.T) {
	fakeLegs(t, func(leg, _ string) ([]models.FlightResult, error) {
		if leg == "BCN->ROM" {
			return nil, errors.New("refused")
		}
		return eur(100), nil
	})
	result, err := OptimizeMultiCity(t.Context(), "HEL", []string{"BCN", "ROM"}, withReturn)
	if err != nil || !result.Success {
		t.Fatalf("result = %+v, %v, want the order HEL, ROM, BCN priced", result, err)
	}
	raw, _ := json.Marshal(result)
	if !strings.Contains(string(raw), `"unpriced_legs"`) || len(result.UnpricedLegs) != 1 || result.UnpricedLegs[0] != "BCN->ROM on 2027-07-11 (search failed)" {
		t.Errorf("result %s, want unpriced_legs naming BCN->ROM, its day and why", raw)
	}
}

// A city listed twice is refused before any search.
func TestMIK11533_MultiCityRefusesACityListedTwice(t *testing.T) {
	seen := fakeLegs(t, func(string, string) ([]models.FlightResult, error) { return eur(100), nil })
	_, err := OptimizeMultiCity(t.Context(), "HEL", []string{"BCN", "bcn"}, withReturn)
	if err == nil || !strings.Contains(err.Error(), "BCN") || !strings.Contains(err.Error(), "twice") {
		t.Errorf("err = %v, want BCN refused as listed twice", err)
	}
	if len(*seen) != 0 {
		t.Errorf("searched %v before refusing", *seen)
	}
}

// On success, as on failure, the unpriced legs are listed up to six, with a
// count of the rest.
func TestMIK11533_MultiCityUnpricedLegsAreCappedOnSuccess(t *testing.T) {
	priced := map[string]bool{"HEL->BCN": true, "BCN->ROM": true, "ROM->PAR": true, "PAR->AMS": true, "AMS->HEL": true}
	fakeLegs(t, func(leg, _ string) ([]models.FlightResult, error) {
		if priced[leg] {
			return eur(100), nil
		}
		return nil, nil
	})
	result, err := OptimizeMultiCity(t.Context(), "HEL", []string{"BCN", "ROM", "PAR", "AMS"}, withReturn)
	if err != nil || !result.Success {
		t.Fatalf("result = %+v, %v, want the one priced order", result, err)
	}
	if n := len(result.UnpricedLegs); n != 7 || result.UnpricedLegs[6] != "and 9 more" {
		t.Errorf("unpriced_legs = %v (%d), want six legs and \"and 9 more\"", result.UnpricedLegs, n)
	}
}
