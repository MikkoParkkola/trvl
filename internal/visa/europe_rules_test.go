package visa

import (
	"strings"
	"testing"
)

// Japanese, South Korean and Singaporean passports are visa-exempt for
// Ireland, Cyprus and the whole Schengen area, Liechtenstein included (#874).
func TestLookupJapanKoreaSingaporeVisaFreeInEurope(t *testing.T) {
	for _, passport := range []string{"JP", "KR", "SG"} {
		for _, dest := range []string{"IE", "CY", "FR", "LI"} {
			got := Lookup(passport, dest).Requirement
			if got.Status != "visa-free" {
				t.Errorf("%s to %s = %+v, want visa-free", passport, dest, got)
			}
			wantStay := map[string]string{"IE": "90 days", "CY": "90 days in 180-day period", "FR": "90 days in 180-day period", "LI": "90 days in 180-day period"}[dest]
			if got.MaxStay != wantStay {
				t.Errorf("%s to %s max stay %q, want %q", passport, dest, got.MaxStay, wantStay)
			}
			if (dest == "IE" || dest == "CY") && !strings.Contains(got.Notes, "outside the Schengen area") {
				t.Errorf("%s to %s notes %q should say it is outside Schengen", passport, dest, got.Notes)
			}
		}
	}
}

// Every strong passport gets a rule-backed answer for Ireland and Cyprus,
// never the no-rule default.
func TestLookupStrongPassportsHaveIrelandAndCyprusRules(t *testing.T) {
	for passport := range strongPassports {
		for _, dest := range []string{"IE", "CY"} {
			if passport == dest {
				continue
			}
			if got := Lookup(passport, dest).Requirement; got.Notes == noRuleNotes {
				t.Errorf("%s to %s falls to the no-rule default", passport, dest)
			}
		}
	}
}

// Liechtenstein is in Schengen, so the visa-free Schengen rule covers it.
func TestLookupLiechtensteinIsSchengen(t *testing.T) {
	if got := Lookup("US", "LI").Requirement; got.Status != "visa-free" {
		t.Errorf("US to LI = %+v, want visa-free", got)
	}
}
