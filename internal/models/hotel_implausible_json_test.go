package models

import (
	"encoding/json"
	"strings"
	"testing"
)

// MIK-11348: the count of hotels dropped for a data-error price is in the JSON
// reply under implausible_omitted, and absent when nothing was dropped.
func TestHotelSearchResultImplausibleOmittedJSON(t *testing.T) {
	none, err := json.Marshal(HotelSearchResult{Success: true})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(none), "implausible_omitted") {
		t.Fatalf("field present with nothing dropped: %s", none)
	}
	some, err := json.Marshal(HotelSearchResult{Success: true, ImplausibleOmitted: 3})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(some), `"implausible_omitted":3`) {
		t.Fatalf("count missing: %s", some)
	}
}
