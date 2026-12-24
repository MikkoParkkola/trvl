package weather

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// The lookup goes to the server named by TRVL_NOMINATIM_URL, with its own
// parameters merged into the query the setting already carries.
func TestGeocodeCityUsesTheConfiguredNominatimServer(t *testing.T) {
	seen := make(chan [3]string, 1) // what the server saw, handed over without sharing variables
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case seen <- [3]string{r.URL.Path, r.URL.Query().Get("q"), r.URL.Query().Get("keep")}:
		default: // a duplicate request must not block the handler; the count is not what this test checks
		}
		_, _ = w.Write([]byte(`[{"lat":"59.91","lon":"10.75"}]`))
	}))
	defer srv.Close()
	t.Setenv("TRVL_NOMINATIM_URL", srv.URL+"/mysearch?keep=1")
	t.Setenv("TRVL_ALLOW_LOCAL_PROVIDERS", "1")

	got, err := geocodeCity(context.Background(), "Settingtown Weather")
	if err != nil || got.lat != 59.91 || got.lon != 10.75 {
		t.Fatalf("geocodeCity = %+v, %v", got, err)
	}
	if g := <-seen; g[0] != "/mysearch" || !strings.EqualFold(g[1], "Settingtown Weather") || g[2] != "1" {
		t.Fatalf("server saw %v", g)
	}
}
