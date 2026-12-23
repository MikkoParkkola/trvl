package visa

import (
	"strings"
	"testing"
)

// Every answer that comes from a rule carries the date of the rule data;
// the no-rule default is checked separately below.
func TestLookupStampsRulesReviewDate(t *testing.T) {
	pairs := [][2]string{{"FI", "FI"}, {"FI", "SE"}, {"FI", "JP"}, {"US", "TH"}}
	for _, p := range pairs {
		got := Lookup(p[0], p[1])
		if got.RulesAsOf != RulesAsOf || got.RulesAsOf == "" {
			t.Errorf("Lookup(%s, %s).RulesAsOf = %q, want %q", p[0], p[1], got.RulesAsOf, RulesAsOf)
		}
	}
}

// Ireland is outside Schengen: no 90/180 rule, no ETIAS, and British citizens
// travel there under the Common Travel Area.
func TestLookupIrelandIsNotSchengen(t *testing.T) {
	us := Lookup("US", "IE").Requirement
	if us.Status != "visa-free" || strings.Contains(us.MaxStay, "180") || strings.Contains(us.Notes, "Schengen area visa-free") || strings.Contains(us.Notes, "ETIAS") {
		t.Errorf("US to Ireland = %+v, want visa-free without Schengen or ETIAS terms", us)
	}
	gb := Lookup("GB", "IE").Requirement
	if gb.Status != "freedom-of-movement" || !strings.Contains(gb.Notes, "Common Travel Area") {
		t.Errorf("GB to Ireland = %+v, want Common Travel Area freedom of movement", gb)
	}
}

// The Schengen note no longer promises ETIAS "from 2026".
func TestLookupSchengenNoteHasNoStaleETIASDate(t *testing.T) {
	notes := Lookup("US", "FR").Requirement.Notes
	if strings.Contains(notes, "2026") {
		t.Errorf("Schengen note %q still dates ETIAS to 2026", notes)
	}
}

// Cyprus is in the EU but outside Schengen, so its note must not call it
// Schengen entry.
func TestLookupCyprusIsNotSchengen(t *testing.T) {
	cy := Lookup("US", "CY").Requirement
	if cy.Status != "visa-free" || strings.Contains(cy.Notes, "Schengen area visa-free") {
		t.Errorf("US to Cyprus = %+v, want visa-free without the Schengen entry note", cy)
	}
}

// The no-rule default is not data, but it still names the table's date.
func TestLookupNoRuleDefaultHasTheDate(t *testing.T) {
	codes := ListCountries()
	for _, from := range codes {
		for _, to := range codes {
			got := Lookup(from, to)
			if got.Requirement.Notes != noRuleNotes {
				continue
			}
			if got.RulesAsOf != RulesAsOf {
				t.Fatalf("%s to %s is the no-rule default but carries rules_as_of %q", from, to, got.RulesAsOf)
			}
			return
		}
	}
	t.Fatal("no passport pair fell through to the no-rule default")
}
