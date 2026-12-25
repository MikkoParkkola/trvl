package models

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestGroundOfferLine(t *testing.T) {
	o := GroundOffer{Provider: "tallink", Code: "27HAPPY", Title: "New season", Discount: "Save up to 50%",
		ValidUntil: "2027-05-31", URL: "https://www.tallink.com/offers", Note: GroundOfferNote}
	got := o.Line()
	for _, want := range []string{"Tallink code 27HAPPY", "New season", "Save up to 50%", "travel until 2027-05-31", "selected departures", "https://www.tallink.com/offers"} {
		if !strings.Contains(got, want) {
			t.Errorf("Line() = %q, missing %q", got, want)
		}
	}
	bare := GroundOffer{Provider: "tallink", Code: "LASTMINUTE", URL: "u", Note: GroundOfferNote}.Line()
	if strings.Contains(bare, "travel until") || strings.Contains(bare, ",,") {
		t.Errorf("bare Line() = %q", bare)
	}
}

func TestGroundSearchResultOffersJSONIsAdditive(t *testing.T) {
	b, _ := json.Marshal(GroundSearchResult{})
	if strings.Contains(string(b), "offers") {
		t.Errorf("empty result carries offers: %s", b)
	}
	b, _ = json.Marshal(GroundSearchResult{Offers: []GroundOffer{{Provider: "tallink", Code: "ABC"}}})
	if !strings.Contains(string(b), `"offers":[{"provider":"tallink","code":"ABC"`) {
		t.Errorf("offers JSON = %s", b)
	}
}
