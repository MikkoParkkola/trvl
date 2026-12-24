package mcp

import (
	"testing"

	"github.com/MikkoParkkola/trvl/internal/models"
)

// TestGroundPriceLabelShowsCheckDate pins that the MCP summary shows the
// provider's price check date on an estimated price, the same way the CLI
// table does, and leaves an estimate without a check time unchanged.
func TestGroundPriceLabelShowsCheckDate(t *testing.T) {
	checked := models.GroundRoute{Price: 8, Currency: "USD", PriceProvenance: models.PriceEstimated, PriceCheckedAt: "2026-12-22T10:00:00+07:00"}
	if got := groundPriceLabel(checked); got != "~$8 (est., checked 2026-12-22)" {
		t.Errorf("label = %q", got)
	}
	plain := models.GroundRoute{Price: 22, Currency: "EUR", PriceProvenance: models.PriceEstimated}
	if got := groundPriceLabel(plain); got != "~€22 (est.)" {
		t.Errorf("label = %q", got)
	}
}
