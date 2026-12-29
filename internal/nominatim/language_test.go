package nominatim

import (
	"net/http"
	"testing"
)

// Without a language, the public server takes "Athens" for the one in Georgia, USA.
func TestLookup_AsksForEnglishNames(t *testing.T) {
	var language string
	useServer(t, func(w http.ResponseWriter, r *http.Request) {
		language = r.Header.Get("Accept-Language")
		_, _ = w.Write([]byte(oneHit))
	})
	if _, err := Lookup(t.Context(), "Athens"); err != nil || language != "en" {
		t.Errorf("Accept-Language %q, error %v; want en", language, err)
	}
}
