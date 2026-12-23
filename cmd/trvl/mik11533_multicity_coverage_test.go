package main

import (
	"strings"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/models"
	"github.com/MikkoParkkola/trvl/internal/trip"
)

// The multi-city table says when the route is only the best among the priced
// orders, and which legs had no price.
func TestMIK11533_MultiCityTableSaysCoverageIsPartial(t *testing.T) {
	models.UseColor = false
	out := captureStdout(t, func() {
		_ = printMultiCityTable(&trip.MultiCityResult{
			Success: true, HomeAirport: "HEL", OptimalOrder: []string{"ROM", "BCN"}, TotalCost: 300, Currency: "EUR",
			UnpricedLegs: []string{"BCN->ROM (search failed)"},
		})
	})
	if !strings.Contains(out, "best among priced routes") || !strings.Contains(out, "BCN->ROM (search failed)") || strings.Contains(out, "optimal order found") {
		t.Errorf("table = %q, want it to say best among priced routes, name BCN->ROM, and claim no optimal order", out)
	}
}
