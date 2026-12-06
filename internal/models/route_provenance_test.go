package models

import (
	"encoding/json"
	"strings"
	"testing"
)

// MIK-11055: a route itinerary whose total is not known says so in JSON, and a
// priced one carries no label.
func TestRouteItineraryPriceProvenanceJSON(t *testing.T) {
	b, _ := json.Marshal(RouteItinerary{PriceProvenance: PriceUnavailable})
	if !strings.Contains(string(b), `"price_provenance":"unavailable"`) || !strings.Contains(string(b), `"total_price":0`) || !strings.Contains(string(b), `"currency":""`) {
		t.Errorf("fare-less itinerary JSON: %s", b)
	}
	b, _ = json.Marshal(RouteItinerary{TotalPrice: 70, Currency: "EUR"})
	if strings.Contains(string(b), "price_provenance") {
		t.Errorf("priced itinerary JSON carries a label: %s", b)
	}
}
