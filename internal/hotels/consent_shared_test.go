package hotels

import (
	"testing"

	"github.com/MikkoParkkola/trvl/internal/batchexec"
)

// MIK-11488: Google Hotels and the Flights results page use one consent-page
// check. Every marker either recognises must give the same answer on both
// paths, so the two can no longer drift apart.
func TestHotelsConsentCheckIsTheSharedOne(t *testing.T) {
	for _, page := range []string{
		"<html>consent.google.com</html>",
		`<form action="https://consent.google.com/save">`,
		`<input id="SOCS">`,
		"<html>SOCS consentheading</html>",
		"<html>normal hotel search results</html>",
		"<html>SOCS alone is not a consent page</html>",
	} {
		hotels, shared := isGoogleConsentPage([]byte(page)), batchexec.GoogleConsentPage([]byte(page))
		if hotels != shared {
			t.Errorf("%q: hotels says %v, the shared check says %v", page, hotels, shared)
		}
	}
}
