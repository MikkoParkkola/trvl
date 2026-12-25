package mcp

import (
	"context"
	"strings"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/ground"
	"github.com/MikkoParkkola/trvl/internal/models"
)

// TestSearchGroundCarriesTallinkOffers: the reply's text and structured JSON
// both carry the offers the search attached, and a search without any omits
// the field.
func TestSearchGroundCarriesTallinkOffers(t *testing.T) {
	orig := searchGroundByNameFunc
	t.Cleanup(func() { searchGroundByNameFunc = orig })
	offer := models.GroundOffer{Provider: "tallink", Code: "27HAPPY", Discount: "Save up to 50%",
		ValidUntil: "2027-05-31", URL: "https://www.tallink.com/offers", Note: models.GroundOfferNote}
	var offers []models.GroundOffer
	searchGroundByNameFunc = func(context.Context, string, string, string, ground.SearchOptions) (*models.GroundSearchResult, error) {
		return &models.GroundSearchResult{Success: true, Count: 1, Offers: offers,
			Routes: []models.GroundRoute{{Provider: "tallink", Type: "ferry", Price: 40, Currency: "EUR", PriceProvenance: models.PriceLive, Duration: 960}}}, nil
	}

	offers = []models.GroundOffer{offer}
	got := callSearchGround(t, groundContractArgs)
	if got.isError {
		t.Fatalf("isError: %s", got.errText)
	}
	if !strings.Contains(got.userText, "Tallink code 27HAPPY") || !strings.Contains(got.userText, "selected departures") {
		t.Errorf("summary lacks the offer line:\n%s", got.userText)
	}
	list, _ := got.structured["offers"].([]any)
	if len(list) != 1 || list[0].(map[string]any)["code"] != "27HAPPY" {
		t.Errorf("structured offers = %v", got.structured["offers"])
	}

	offers = nil
	got = callSearchGround(t, groundContractArgs)
	if _, ok := got.structured["offers"]; ok || strings.Contains(got.userText, "Tallink code") {
		t.Errorf("offers shown with none attached: %v", got.structured["offers"])
	}
}
