package hotels

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/models"
	"github.com/MikkoParkkola/trvl/internal/nominatim"
	"github.com/MikkoParkkola/trvl/internal/testoffline"
)

// TestMain runs before all tests in the hotels package. It disables live
// auxiliary provider HTTP calls so that unit/integration tests that mock the
// Google Hotels transport do not accidentally fire real requests. Individual
// provider tests that need live or mock-server calls restore the flags
// themselves (or use their own mock transport).
func TestMain(m *testing.M) {
	trivagoEnabled = false
	hometogoEnabled = false
	anyplaceEnabled = false
	uniplacesEnabled = false
	wunderflatsEnabled = false
	housinganywhereEnabled = false
	landingEnabled = false
	spotahomeEnabled = false
	flatioEnabled = false
	bluegroundEnabled = false
	agodaEnabled = false
	expediaEnabled = false
	googleRoomDetailEnabled = false
	SearchBooking = func(_ context.Context, _ string, _ HotelSearchOptions) ([]models.HotelResult, error) {
		return nil, nil
	}
	geoSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(`[]`)) }))
	_ = os.Setenv("TRVL_NOMINATIM_URL", geoSrv.URL+"/search") // no place is known unless a test seeds it
	_ = os.Setenv("TRVL_ALLOW_LOCAL_PROVIDERS", "1")
	code := testoffline.GuardMain(m)
	geoSrv.Close()
	os.Exit(code)
}

// geoTables holds, per running test, the points that test seeded with seedGeoAt. Each test that seeds
// gets its own local Nominatim server, and the place cache is scoped to the server, so seeds never leak
// from one test into another.
var geoTables sync.Map // test name -> *geoTable

type geoTable struct {
	sync.Mutex
	m map[string][2]float64
}

func (g *geoTable) answer(w http.ResponseWriter, r *http.Request) {
	q := strings.ToLower(strings.Join(strings.Fields(r.URL.Query().Get("q")), " "))
	g.Lock()
	pt, ok := g.m[q]
	g.Unlock()
	if !ok {
		_, _ = w.Write([]byte(`[]`))
		return
	}
	_, _ = fmt.Fprintf(w, `[{"lat":"%v","lon":"%v"}]`, pt[0], pt[1])
}

// start points the Nominatim setting at a new server answering from this table, for the rest of the test.
func (g *geoTable) start(t *testing.T) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(g.answer))
	t.Setenv("TRVL_NOMINATIM_URL", fmt.Sprintf("%s/%d/search", srv.URL, geoServers.Add(1)))
	t.Cleanup(srv.Close)
}

// geoServers gives every server a path of its own. A new server can get a closed one's port, and the
// place cache is keyed by the full address, so the port alone would bring back the old server's places.
var geoServers atomic.Int64

// repoint is for a test that moves an already seeded place: the place cache is scoped to the server, so
// a new server starts cold and every seeded place is resolved again from the updated table.
func (g *geoTable) repoint(t *testing.T) {
	t.Helper()
	g.start(t)
	g.Lock()
	places := make([]string, 0, len(g.m))
	for q := range g.m {
		places = append(places, q)
	}
	g.Unlock()
	for _, q := range places {
		if _, err := nominatim.Lookup(context.Background(), q); err != nil {
			t.Fatalf("re-resolving %q: %v", q, err)
		}
	}
}

// geoTableFor starts this test's Nominatim server on first use and points the setting at it.
func geoTableFor(t *testing.T) *geoTable {
	t.Helper()
	if v, ok := geoTables.Load(t.Name()); ok {
		return v.(*geoTable)
	}
	g := &geoTable{m: map[string][2]float64{}}
	g.start(t)
	geoTables.Store(t.Name(), g)
	t.Cleanup(func() { geoTables.Delete(t.Name()) })
	return g
}
