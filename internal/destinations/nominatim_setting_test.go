package destinations

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestNominatimLookupUsesTheConfiguredServerWhenNoTestOverrideIsSet(t *testing.T) {
	var gotPath, gotQ string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotQ = r.URL.Path, r.URL.Query().Get("q")
		_, _ = w.Write([]byte(`[{"lat":"59.91","lon":"10.75","address":{"country_code":"no"}}]`))
	}))
	defer srv.Close()
	t.Setenv("TRVL_NOMINATIM_URL", srv.URL+"/mysearch")
	prev := setTestNominatimURL("")
	defer setTestNominatimURL(prev)

	got, err := nominatimLookup(context.Background(), "Settingtown Destinations")
	if err != nil || got.Lat != 59.91 || got.Lon != 10.75 {
		t.Fatalf("nominatimLookup = %+v, %v", got, err)
	}
	if gotPath != "/mysearch" || gotQ != "Settingtown Destinations" {
		t.Fatalf("server saw path=%q q=%q", gotPath, gotQ)
	}
}
