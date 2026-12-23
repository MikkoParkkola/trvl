package ground

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestGeocodeCityUsesTheConfiguredNominatimServer(t *testing.T) {
	seen := make(chan [2]string, 1) // what the server saw, handed over without sharing variables
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case seen <- [2]string{r.URL.Path, r.URL.Query().Get("q")}:
		default: // a duplicate request must not block the handler; the count is not what this test checks
		}
		_, _ = w.Write([]byte(`[{"lat":"59.91","lon":"10.75"}]`))
	}))
	defer srv.Close()
	t.Setenv("TRVL_NOMINATIM_URL", srv.URL+"/mysearch")
	t.Setenv("TRVL_ALLOW_LOCAL_PROVIDERS", "1") // ground's client refuses loopback addresses otherwise

	got, err := geocodeCity(context.Background(), "Settingtown Ground")
	if err != nil || got.lat != 59.91 || got.lon != 10.75 {
		t.Fatalf("geocodeCity = %+v, %v", got, err)
	}
	if g := <-seen; g[0] != "/mysearch" || g[1] != "Settingtown Ground" {
		t.Fatalf("server saw %v", g)
	}
}
