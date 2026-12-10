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
// airport. Berlin Tegel (TXL) closed, so it is the only airport allowed to be
// missing from the shared table; any other missing airport fails.
// correctedRegions are old-table airports whose golden value was wrong, so the
// golden is not regenerated. The Middle East box (lon 25-60) claimed the Greek
// islands HER, JMK, JTR and RHO; the Africa box claimed the Spanish Canary
// Islands LPA and TFS. All six are Europe.
var correctedRegions = map[string]string{
	"HER": "europe", "JMK": "europe", "JTR": "europe", "RHO": "europe", // Greece
	"LPA": "europe", "TFS": "europe", // Canary Islands, Spain
}

func TestAirportRegion_UnchangedForOldTableAirports(t *testing.T) {
	f, err := os.Open("testdata/old_regions.golden")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		code, want, ok := strings.Cut(strings.TrimSpace(sc.Text()), " ")
		if !ok {
			t.Fatalf("bad golden line %q", sc.Text())
		}
		if code == "TXL" {
			continue
		}
		if _, known := models.LookupAirport(code); !known {
			t.Errorf("%s was in the old table but has no airport record", code)
			continue
		}
		if fixed, ok := correctedRegions[code]; ok {
			if want == fixed {
				t.Errorf("%s is listed as corrected but the golden already says %s", code, want)
			}
			want = fixed
		}
		if got := airportRegion(code); got != want {
			t.Errorf("airportRegion(%s) = %q, want %q (as before the table merge)", code, got, want)
		}
	}
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}
}
