package models

import (
	"encoding/json"
	"strings"
	"testing"
)

// A destination answer with no note must serialise exactly as before the field existed; a note is written
// as "note" and read back.
func TestDestinationInfoNoteIsOmittedWhenEmptyAndRoundTripsWhenSet(t *testing.T) {
	t.Parallel()
	plain, err := json.Marshal(DestinationInfo{Location: "Oslo"})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(plain), `"note"`) {
		t.Fatalf("an empty note must not appear: %s", plain)
	}
	withNote, err := json.Marshal(DestinationInfo{Location: "Oslo", Note: "Destination info unavailable right now."})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(withNote), `"note":"Destination info unavailable right now."`) {
		t.Fatalf("the note must be written as note: %s", withNote)
	}
	var back DestinationInfo
	if err := json.Unmarshal(withNote, &back); err != nil || back.Note != "Destination info unavailable right now." || back.Location != "Oslo" {
		t.Fatalf("read back = %+v, %v", back, err)
	}
}
