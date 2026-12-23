package ground

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestGeocodeCityUsesTheConfiguredNominatimServer(t *testing.T) {
	var gotPath, gotQ string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotQ = r.URL.Path, r.URL.Query().Get("q")
		_, _ = w.Write([]byte(`[{"lat":"59.91","lon":"10.75"}]`))
	}))
	defer srv.Close()
	t.Setenv("TRVL_NOMINATIM_URL", srv.URL+"/mysearch")
	t.Setenv("TRVL_ALLOW_LOCAL_PROVIDERS", "1") // ground's client refuses loopback addresses otherwise

	got, err := geocodeCity(context.Background(), "Settingtown Ground")
	if err != nil || got.lat != 59.91 || got.lon != 10.75 {
		t.Fatalf("geocodeCity = %+v, %v", got, err)
	}
	if gotPath != "/mysearch" || gotQ != "Settingtown Ground" {
		t.Fatalf("server saw path=%q q=%q", gotPath, gotQ)
	}
}
