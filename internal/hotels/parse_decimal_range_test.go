package hotels

import (
	"os"
	"testing"
)

// MIK-11348 root cause: Spotahome's displayPrice is sometimes a range such as
// "1703-3665". parseDecimal dropped the dash and read 17033665, so a monthly
// flat showed as a 17-million-euro rent. A range reads as its low end.
func TestParseDecimalReadsRangeAsLowEnd(t *testing.T) {
	for in, want := range map[string]float64{
		"1703-3665":   1703,
		"1785-3469":   1785,
		"1,400-1,500": 1400,
		"3665-1703":   1703, // written high to low
		"3665–1703":   1703,
		"1703–3665":   1703, // en dash
		"1703—3665":   1703, // em dash
		"1703 - 3665": 1703,
		"-1550":       -1550, // a leading minus is a sign, not a range
		"EUR -5":      -5,
		"1550":        1550,
		"EUR 61.5":    61.5,
		"":            0,
	} {
		if got := parseDecimal(in); got != want {
			t.Errorf("parseDecimal(%q) = %v, want %v", in, got, want)
		}
	}
}

func TestSpotahomeFixtureHasNoRangeMisreads(t *testing.T) {
	raw, err := os.ReadFile("testdata/spotahome_lisbon.data")
	if err != nil {
		t.Fatal(err)
	}
	rows, err := parseSpotahomeData(raw, "lisbon", "EUR")
	if err != nil || len(rows) == 0 {
		t.Fatalf("rows = %d, err = %v", len(rows), err)
	}
	for _, h := range rows {
		if h.Price > 20000 {
			t.Errorf("%q parsed as %v a month: a price range was misread", h.Name, h.Price)
		}
	}
}
