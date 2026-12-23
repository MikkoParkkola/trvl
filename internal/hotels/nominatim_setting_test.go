package hotels

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestNominatimLookupUsesTheConfiguredServer(t *testing.T) {
	var gotPath, gotQ string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotQ = r.URL.Path, r.URL.Query().Get("q")
		_, _ = w.Write([]byte(`[{"lat":"59.91","lon":"10.75"}]`))
	}))
	defer srv.Close()
	t.Setenv("TRVL_NOMINATIM_URL", srv.URL+"/mysearch")

	got, err := nominatimLookup(context.Background(), "Settingtown Hotels")
	if err != nil || got.lat != 59.91 || got.lon != 10.75 {
		t.Fatalf("nominatimLookup = %+v, %v", got, err)
	}
	if gotPath != "/mysearch" || gotQ != "Settingtown Hotels" {
		t.Fatalf("server saw path=%q q=%q", gotPath, gotQ)
	}
}
