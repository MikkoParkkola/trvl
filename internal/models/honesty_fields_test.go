package models

import (
	"encoding/json"
	"strings"
	"testing"
)

// MIK-11051 / MIK-11043: the new output fields reach JSON, and stay absent
// when unset so existing consumers see no change.
func TestHonestyFieldsInJSON(t *testing.T) {
	b, _ := json.Marshal(FlightResult{Price: 0, PriceProvenance: PriceUnavailable})
	if !strings.Contains(string(b), `"price_provenance":"unavailable"`) {
		t.Errorf("unpriced flight JSON lacks the label: %s", b)
	}
	b, _ = json.Marshal(FlightResult{Price: 120, Currency: "EUR"})
	if strings.Contains(string(b), "price_provenance") {
		t.Errorf("priced flight JSON carries a provenance label: %s", b)
	}

	b, _ = json.Marshal(RouteSearchResult{
		ProviderStatuses: []ProviderStatus{{ID: "db", Status: StatusTimeout}},
		Completeness:     ComputeCompleteness([]ProviderStatus{{ID: "db", Status: StatusTimeout}}),
	})
	for _, want := range []string{`"provider_statuses":[`, `"id":"db"`, `"completeness":{`, `"missing":["db"]`} {
		if !strings.Contains(string(b), want) {
			t.Errorf("route JSON lacks %s: %s", want, b)
		}
	}
}
