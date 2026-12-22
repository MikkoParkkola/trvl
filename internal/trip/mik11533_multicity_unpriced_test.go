package trip

import (
	"strings"
	"testing"
)

// A route through a leg with no fare is not a route with a made-up price: it is
// left out, and the total is that of a route every leg of which has a fare.
func TestMIK11533_MultiCityRouteWithAnUnpricedLegIsLeftOut(t *testing.T) {
	prices := map[string]float64{
		"H->A": 100, "A->B": 50, "B->H": 80, // H, A, B: 230
		"H->B": 120, "B->A": 60, // H, B, A needs A->H: no fare
	}
	cur := map[string]string{"H->A": "EUR", "A->B": "EUR", "B->H": "EUR", "H->B": "EUR", "B->A": "EUR"}
	result := optimizeRoute("H", []string{"A", "B"}, prices, cur)
	if !result.Success || result.TotalCost != 230 || strings.Join(result.OptimalOrder, ",") != "A,B" {
		t.Fatalf("result = %+v, want the one priced route A,B at 230", result)
	}
	if result.WorstCost != 230 || result.Savings != 0 || result.Permutations != 1 {
		t.Errorf("worst = %v, savings = %v, permutations = %d, want 230 / 0 / 1: only the priced route counts", result.WorstCost, result.Savings, result.Permutations)
	}
}

// With no route whose legs all have a fare there is no total at all, and the
// answer names legs that lack one.
func TestMIK11533_MultiCityWithNoPricedRouteHasNoTotal(t *testing.T) {
	result := optimizeRoute("H", []string{"A", "B"}, map[string]float64{"H->A": 100}, map[string]string{})
	if result.Success || result.TotalCost != 0 {
		t.Fatalf("result = %+v, want a failure with no total", result)
	}
	if !strings.Contains(result.Error, "no fare for") || !strings.Contains(result.Error, "A->H") {
		t.Errorf("error = %q, want the legs without a fare named", result.Error)
	}
}
