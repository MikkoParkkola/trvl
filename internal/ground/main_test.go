package ground

import (
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
)

// TestMain points the shared place lookup at a local server that knows no place, so no test can reach
// the public Nominatim server by accident. A test that needs an answer starts its own server (see
// useNominatim); the place cache is scoped to the server it asked.
func TestMain(m *testing.M) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(`[]`)) }))
	_ = os.Setenv("TRVL_NOMINATIM_URL", srv.URL+"/search") // loopback is refused by the guard unless a test opts in: a lookup fails, never reaches the public server
	code := m.Run()
	srv.Close()
	os.Exit(code)
}
