package hotels

import (
	"testing"

	"github.com/MikkoParkkola/trvl/internal/batchexec"
)

// MIK-11488: Google Hotels and the Flights results page use one consent-page
// check. Each page has an explicit expected answer, so the test does not take
// either check as its own oracle; both must give that answer.
func TestHotelsConsentCheckIsTheSharedOne(t *testing.T) {
	for _, tc := range []struct {
		page    string
		consent bool
	}{
		{"<html>consent.google.com</html>", true},
		// A regional consent host: only the form-action rule matches it.
		{`<form action="https://consent.google.de/save" method="POST">`, true},
		{`<input id="SOCS">`, true},
		{"<html>SOCS consentheading</html>", true},
		{"<html>normal hotel search results</html>", false},
		{"<html>SOCS alone is not a consent page</html>", false},
	} {
		if got := isGoogleConsentPage([]byte(tc.page)); got != tc.consent {
			t.Errorf("hotels %q = %v, want %v", tc.page, got, tc.consent)
		}
		if got := batchexec.GoogleConsentPage([]byte(tc.page)); got != tc.consent {
			t.Errorf("shared %q = %v, want %v", tc.page, got, tc.consent)
		}
	}
}
