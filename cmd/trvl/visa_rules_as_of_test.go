package main

import (
	"strings"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/visa"
)

// The CLI names the date of the rule data for an answer that comes from a
// rule, and leaves it out for the no-rule default, which is not data.
func TestPrintVisaResultShowsRulesDateOnlyForRuleAnswers(t *testing.T) {
	ruled := captureStdout(t, func() { _ = printVisaResult(visa.Lookup("FI", "JP")) })
	if !strings.Contains(ruled, "Rules as of "+visa.RulesAsOf) {
		t.Errorf("rule answer output lacks the rules date:\n%s", ruled)
	}
	unruled := visa.Lookup("FI", "JP")
	unruled.RulesAsOf = ""
	if out := captureStdout(t, func() { _ = printVisaResult(unruled) }); strings.Contains(out, "Rules as of") {
		t.Errorf("answer without a rules date still prints one:\n%s", out)
	}
}
