package main

import (
	"context"
	"strings"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/models"
)

// TestPrintGroundTableShowsTallinkOffers: the table is followed by one line per
// code that says the code is not applied to the fares above.
func TestPrintGroundTableShowsTallinkOffers(t *testing.T) {
	result := &models.GroundSearchResult{
		Success: true, Count: 1,
		Routes: []models.GroundRoute{{Provider: "tallink", Type: "ferry", Price: 40, Currency: "EUR", PriceProvenance: models.PriceLive}},
		Offers: []models.GroundOffer{{Provider: "tallink", Code: "27HAPPY", Title: "New season", Discount: "Save up to 50%",
			ValidUntil: "2027-05-31", URL: "https://www.tallink.com/offers", Note: models.GroundOfferNote}},
	}
	out := captureStdout(t, func() { _ = printGroundTable(context.Background(), "", result) })
	if !strings.Contains(out, "Tallink code 27HAPPY") || !strings.Contains(out, "https://www.tallink.com/offers") {
		t.Errorf("table output lacks the offer line:\n%s", out)
	}
	result.Offers = nil
	out = captureStdout(t, func() { _ = printGroundTable(context.Background(), "", result) })
	if strings.Contains(out, "Tallink code") {
		t.Errorf("offer line shown without offers:\n%s", out)
	}
}
