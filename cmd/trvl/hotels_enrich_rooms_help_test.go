package main

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

// The help promises how many hotels are asked and when the room step stops.
// Both numbers live in the search, so read them there.
func TestHotelsEnrichRoomsHelpMatchesTheSearch(t *testing.T) {
	src, err := os.ReadFile("../../internal/hotels/room_enrichment.go")
	if err != nil {
		t.Fatal(err)
	}
	usage := hotelsCmd().Flags().Lookup("enrich-rooms").Usage
	for pattern, phrase := range map[string]string{
		`hotelRoomsDoneBy = (\d+) \* time\.Second`: "Stops N seconds into the search",
		`const limit = (\d+) // hotels`:            "top N results",
	} {
		m := regexp.MustCompile(pattern).FindSubmatch(src)
		if m == nil {
			t.Fatalf("%q not found in room_enrichment.go", pattern)
		}
		if want := strings.Replace(phrase, "N", string(m[1]), 1); !strings.Contains(usage, want) {
			t.Errorf("--enrich-rooms help lacks %q: %s", want, usage)
		}
	}
}
