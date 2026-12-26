package mcp

import (
	"encoding/json"
	"strings"
	"testing"
)

// MIK-11941: the reply schemas say what a flight price is for.
func TestFlightSchemasSayThePriceIsForAllTravellers(t *testing.T) {
	for name, schema := range map[string]any{"flights": flightSearchOutputSchema(), "dates": dateSearchOutputSchema()} {
		raw, err := json.Marshal(schema)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(raw), "otal for all travellers") {
			t.Errorf("%s schema does not say the price is the total for all travellers", name)
		}
	}
}
