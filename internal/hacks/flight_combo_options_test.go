package hacks

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The other flight sources answer only to the shared client, which
// flights.SearchFlights always uses. A detector that passes a client of its own
// could ask Google alone. rail_fly.go passes the shared one to its test seam.
func TestDetectorsSearchThroughTheSharedClient(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil || len(files) == 0 {
		t.Fatalf("no source files: %v", err)
	}
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") || f == "rail_fly.go" {
			continue
		}
		src, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(src), "flights.SearchFlightsWithClient(") {
			t.Errorf("%s passes its own client; use DetectorInput.searchFlights", f)
		}
	}
}
