package models

import (
	"encoding/json"
	"strings"
	"testing"
)

// MIK-11523: a date range that was not fully searched says so in its JSON
// answer, and a complete range carries no partial field.
func TestDateSearchResultPartialField(t *testing.T) {
	raw, err := json.Marshal(DateSearchResult{Success: true, Partial: "not searched: 2027-04-09 (kiwi refused)"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `"partial":"not searched: 2027-04-09 (kiwi refused)"`) {
		t.Fatalf("partial missing from %s", raw)
	}
	full, _ := json.Marshal(DateSearchResult{Success: true})
	if strings.Contains(string(full), "partial") {
		t.Fatalf("a fully searched range names partial: %s", full)
	}
}
