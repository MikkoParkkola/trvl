package models

import (
	"encoding/json"
	"strings"
	"testing"
)

// MIK-11569: a hotel row says how many rooms were left out of it under the
// name rooms_omitted, and says nothing when its room list is complete.
func TestHotelRowNamesOmittedRooms(t *testing.T) {
	for _, tc := range []struct {
		omitted int
		want    bool
	}{{12, true}, {0, false}} {
		row, err := json.Marshal(HotelResult{Name: "Hotel", RoomsOmitted: tc.omitted})
		if err != nil {
			t.Fatal(err)
		}
		if got := strings.Contains(string(row), `"rooms_omitted":12`); got != tc.want {
			t.Errorf("RoomsOmitted %d: row %s", tc.omitted, row)
		}
		if tc.omitted == 0 && strings.Contains(string(row), "rooms_omitted") {
			t.Errorf("a complete list must not mention rooms_omitted: %s", row)
		}
	}
}
