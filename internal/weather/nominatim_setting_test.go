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
	var gotPath, gotQ, gotKeep string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotQ, gotKeep = r.URL.Path, r.URL.Query().Get("q"), r.URL.Query().Get("keep")
		_, _ = w.Write([]byte(`[{"lat":"59.91","lon":"10.75"}]`))
	}))
	defer srv.Close()
	t.Setenv("TRVL_NOMINATIM_URL", srv.URL+"/mysearch?keep=1")
	t.Setenv("TRVL_ALLOW_LOCAL_PROVIDERS", "1")

	got, err := geocodeCity(context.Background(), "Settingtown Weather")
	if err != nil || got.lat != 59.91 || got.lon != 10.75 {
		t.Fatalf("geocodeCity = %+v, %v", got, err)
	}
	if gotPath != "/mysearch" || !strings.EqualFold(gotQ, "Settingtown Weather") || gotKeep != "1" {
		t.Fatalf("server saw path=%q q=%q keep=%q", gotPath, gotQ, gotKeep)
	}
}
