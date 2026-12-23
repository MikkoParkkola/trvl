package main

import (
	"strings"
	"testing"
)

// A malformed --currency is refused before any search; a lower-case code is
// taken as its upper-case form.
func TestMIK11533_MultiCityRefusesAMalformedCurrency(t *testing.T) {
	for _, code := range []string{"EU R", "EURO", "E1R", "   "} { // a blank code given on purpose is refused too
		cmd := multiCityCmd()
		cmd.SetArgs([]string{"HEL", "--visit", "BCN", "--dates", "2027-07-01,2027-07-08", "--currency", code})
		cmd.SilenceUsage, cmd.SilenceErrors = true, true
		err := cmd.Execute()
		if err == nil || !strings.Contains(err.Error(), "currency") {
			t.Errorf("--currency %q: err = %v, want a currency refusal", code, err)
		}
	}
}
