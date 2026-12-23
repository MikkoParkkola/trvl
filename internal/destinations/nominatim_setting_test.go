package destinations

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

// nominatimResult is the shape of one Nominatim hit in this package's mock servers.
type nominatimResult struct {
	Lat         string            `json:"lat"`
	Lon         string            `json:"lon"`
	DisplayName string            `json:"display_name"`
	Address     map[string]string `json:"address"`
}

// Geocode reads the server named by the shared TRVL_NOMINATIM_URL setting and returns the country code.
func TestGeocodeUsesTheConfiguredServer(t *testing.T) {
	seen := make(chan [2]string, 1) // what the server saw, handed over without sharing variables
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case seen <- [2]string{r.URL.Path, r.URL.Query().Get("q")}:
		default: // a duplicate request must not block the handler; the count is not what this test checks
		}
		_, _ = w.Write([]byte(`[{"lat":"59.91","lon":"10.75","address":{"country_code":"no","city":"Oslo"}}]`))
	}))
	defer srv.Close()
	prev := setTestNominatimURL(srv.URL + "/mysearch")
	defer setTestNominatimURL(prev)

	got, err := Geocode(context.Background(), "Settingtown Destinations")
	if err != nil || got.Lat != 59.91 || got.Lon != 10.75 || got.CountryCode != "NO" || got.Locality != "Oslo" {
		t.Fatalf("Geocode = %+v, %v", got, err)
	}
	if g := <-seen; g[0] != "/mysearch" || g[1] != "Settingtown Destinations" {
		t.Fatalf("server saw %v", g)
	}
}
