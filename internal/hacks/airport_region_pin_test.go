package hacks

import (
	"bufio"
	"os"
	"strings"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/models"
)

// TestAirportRegion_UnchangedForOldTableAirports pins that every airport the
// old hacks coordinate table held keeps the region it had before the tables
// were merged. testdata/old_regions.golden holds one "IATA region" line per
// airport; closed airports (no longer in the shared table) are skipped.
func TestAirportRegion_UnchangedForOldTableAirports(t *testing.T) {
	f, err := os.Open("testdata/old_regions.golden")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	checked := 0
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		code, want, ok := strings.Cut(strings.TrimSpace(sc.Text()), " ")
		if !ok {
			t.Fatalf("bad golden line %q", sc.Text())
		}
		if _, known := models.LookupAirport(code); !known {
			continue
		}
		checked++
		if got := airportRegion(code); got != want {
			t.Errorf("airportRegion(%s) = %q, want %q (as before the table merge)", code, got, want)
		}
	}
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}
	if checked < 80 {
		t.Errorf("only %d golden airports checked, want at least 80", checked)
	}
}
