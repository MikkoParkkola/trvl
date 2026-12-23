package main

import (
	"context"
	"strings"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/models"
)

// TestPrepareGroundRows_EstimateShowsItsCheckDate pins that an estimated price
// with a provider check time shows that date in the price cell, and one
// without a check time keeps the plain estimate marker.
func TestPrepareGroundRows_EstimateShowsItsCheckDate(t *testing.T) {
	routes := []models.GroundRoute{
		{Provider: "baolau", Type: "bus", Price: 8, Currency: "USD", PriceProvenance: models.PriceEstimated, PriceCheckedAt: "2026-12-22T10:00:00+07:00"},
		{Provider: "vikingline", Type: "ferry", Price: 22, Currency: "EUR", PriceProvenance: models.PriceEstimated},
	}
	_, _, rows := prepareGroundRows(context.Background(), "", routes)
	if cell := rows[0][0]; !strings.Contains(cell, "~$8 (est., checked 2026-12-22)") {
		t.Errorf("checked estimate cell = %q, want the check date inside the marker", cell)
	}
	if cell := rows[1][0]; !strings.Contains(cell, "~€22 (est.)") {
		t.Errorf("estimate without a check time = %q, want the plain marker", cell)
	}
}
