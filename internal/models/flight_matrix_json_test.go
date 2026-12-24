package models

import (
	"encoding/json"
	"testing"
)

// MIK-11550: assistants and scripts read the ITA Matrix link as matrix_url and
// matrix_note, so those two names are part of the result's JSON.

func TestFlightSearchResultJSONNamesTheMatrixFields(t *testing.T) {
	with, err := json.Marshal(FlightSearchResult{Success: true, MatrixURL: "https://matrix.example/search", MatrixNote: "note text"})
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := json.Unmarshal(with, &got); err != nil {
		t.Fatal(err)
	}
	if got["matrix_url"] != "https://matrix.example/search" || got["matrix_note"] != "note text" {
		t.Errorf("JSON = %s, want matrix_url and matrix_note", with)
	}

	without, err := json.Marshal(FlightSearchResult{Success: true})
	if err != nil {
		t.Fatal(err)
	}
	var bare map[string]any
	if err := json.Unmarshal(without, &bare); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"matrix_url", "matrix_note"} {
		if _, ok := bare[key]; ok {
			t.Errorf("%s is present with no link: %s", key, without)
		}
	}
}
