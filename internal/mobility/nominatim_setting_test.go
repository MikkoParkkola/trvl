package mobility

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestGeocodeUsesTheConfiguredNominatimServer(t *testing.T) {
	var gotPath, gotQ string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotQ = r.URL.Path, r.URL.Query().Get("q")
		_, _ = w.Write([]byte(`[{"lat":"59.91","lon":"10.75"}]`))
	}))
	defer srv.Close()
	t.Setenv("TRVL_NOMINATIM_URL", srv.URL+"/mysearch")
	t.Setenv("TRVL_ALLOW_LOCAL_PROVIDERS", "1")

	lat, lon, err := geocode(context.Background(), "Settingtown Bikes")
	if err != nil || lat != 59.91 || lon != 10.75 {
		t.Fatalf("geocode = %v, %v, %v", lat, lon, err)
	}
	if gotPath != "/mysearch" || gotQ != "Settingtown Bikes" {
		t.Fatalf("server saw path=%q q=%q", gotPath, gotQ)
	}
}
