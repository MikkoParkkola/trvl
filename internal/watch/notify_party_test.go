package watch

import (
	"bytes"
	"strings"
	"testing"
)

// MIK-11941: a flight watch always asks for one adult, and its alerts say so.
func TestNotify_FlightPricesAreForOneAdult(t *testing.T) {
	for _, r := range []CheckResult{
		{BelowGoal: true}, {PriceDropAlert: true}, {},
	} {
		for kind, want := range map[string]bool{"flight": true, "hotel": false} {
			r.Watch = Watch{Type: kind, Origin: "HEL", Destination: "NRT", BelowPrice: 500}
			r.NewPrice, r.Currency = 450, "EUR"
			var buf bytes.Buffer
			(&Notifier{Out: &buf}).Notify(r)
			if got := strings.Contains(buf.String(), "450 EUR for one adult"); got != want {
				t.Errorf("%s watch: %q, says one adult = %v, want %v", kind, buf.String(), got, want)
			}
		}
	}
}
