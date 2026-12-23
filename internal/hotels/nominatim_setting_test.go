package hotels

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestResolveLocationUsesTheConfiguredServer(t *testing.T) {
	var gotPath, gotQ string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotQ = r.URL.Path, r.URL.Query().Get("q")
		_, _ = w.Write([]byte(`[{"lat":"59.91","lon":"10.75"}]`))
	}))
	defer srv.Close()
	t.Setenv("TRVL_NOMINATIM_URL", srv.URL+"/mysearch")

	lat, lon, err := ResolveLocation(context.Background(), "Settingtown Hotels")
	if err != nil || lat != 59.91 || lon != 10.75 {
		t.Fatalf("ResolveLocation = %v, %v, %v", lat, lon, err)
	}
	if gotPath != "/mysearch" || gotQ != "Settingtown Hotels" {
		t.Fatalf("server saw path=%q q=%q", gotPath, gotQ)
	}
}
