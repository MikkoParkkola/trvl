package models

import (
	"encoding/json"
	"strings"
	"testing"
)

// MIK-11488 RT.2: a round trip's unranked fares are part of its JSON answer,
// and the row ids it counts with stay internal.
func TestUnrankedFaresSerializeAndRowIDsStayInternal(t *testing.T) {
	res := FlightSearchResult{
		Success:       true,
		Flights:       []FlightResult{{Price: 90, Currency: "EUR", SourceRows: []string{"kiwi#native#0"}}},
		UnrankedFares: []FlightResult{{Price: 70, Currency: "GBP", SourceRows: []string{"kiwi#native#1"}}},
	}
	raw, err := json.Marshal(res)
	if err != nil {
		t.Fatal(err)
	}
	out := string(raw)
	if !strings.Contains(out, `"unranked_fares":[{`) || !strings.Contains(out, `"currency":"GBP"`) {
		t.Fatalf("unranked fares missing from %s", out)
	}
	if strings.Contains(out, "kiwi#native") {
		t.Fatalf("row ids leaked into the JSON answer: %s", out)
	}
	empty, _ := json.Marshal(FlightSearchResult{Success: true})
	if strings.Contains(string(empty), "unranked_fares") {
		t.Fatalf("an answer with no unranked fares still names the field: %s", empty)
	}
}
