package providers

import (
	"context"
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/MikkoParkkola/trvl/internal/testutil"
)

// loadShippedDefinition returns the embedded definition with its endpoint
// pointed at a local test server.
func loadShippedDefinition(t *testing.T, id, endpoint string) *ProviderConfig {
	t.Helper()
	data, err := providerDefinitions.ReadFile("definitions/" + id + ".json")
	if err != nil {
		t.Fatalf("read embedded %s: %v", id, err)
	}
	var cfg ProviderConfig
	if err := json.Unmarshal(data, &cfg); err != nil {
		t.Fatalf("parse embedded %s: %v", id, err)
	}
	cfg.Endpoint = strings.Replace(cfg.Endpoint, "https://www.airbnb.com", endpoint, 1)
	cfg.TLS.Fingerprint = "standard" // the test server speaks plain HTTP
	cfg.RateLimit = RateLimitConfig{RequestsPerSecond: 100, Burst: 10}
	return &cfg
}

func TestAirbnbShippedButDisabledByDefault(t *testing.T) {
	reg, err := newSourceRegistry(t.TempDir())
	if err != nil {
		t.Fatalf("newSourceRegistry: %v", err)
	}
	if reg.Get("airbnb") == nil {
		t.Fatal("airbnb definition is not embedded")
	}
	if reg.IsEnabled("airbnb") {
		t.Fatal("airbnb must stay off until the user enables it (robots.txt disallows search)")
	}
	for _, cfg := range reg.ListByCategory("hotels") {
		if cfg.ID == "airbnb" {
			t.Fatal("disabled airbnb appears in the searched provider list")
		}
	}
}

func TestAirbnbBuiltinParsesSearchPage(t *testing.T) {
	page, err := os.ReadFile("testdata/airbnb_search_lisbon.html")
	if err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var paths, queries []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		paths = append(paths, r.URL.EscapedPath())
		queries = append(queries, r.URL.RawQuery)
		mu.Unlock()
		if r.URL.Query().Get("cursor") != "" {
			http.Error(w, "later page down", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write(page)
	}))
	defer srv.Close()

	cfg := loadShippedDefinition(t, "airbnb", srv.URL)
	bounds := &Bounds{South: 38.50, North: 38.95, West: -9.50, East: -8.95} // wider than the fixed box
	hotels, err := NewRuntime(emptyLegacyRegistry(t)).searchProvider(context.Background(), cfg, "Lisbon, Portugal", 38.72, -9.14,
		"2027-02-10", "2027-02-13", "EUR", 2, &HotelFilterParams{Bounds: bounds})
	if err != nil {
		t.Fatalf("searchProvider: %v", err)
	}
	if len(hotels) != 2 {
		t.Fatalf("got %d listings, want 2 (a failing later page keeps page one)", len(hotels))
	}
	h := hotels[1]
	if h.HotelID != "25277291" {
		t.Errorf("hotel_id = %q, want decoded listing number 25277291", h.HotelID)
	}
	if h.BookingURL != "https://www.airbnb.com/rooms/25277291" {
		t.Errorf("booking_url = %q", h.BookingURL)
	}
	if h.Name != "Charming Apartment on Avenida da Liberdade, Lisbon" {
		t.Errorf("name = %q", h.Name)
	}
	if math.Abs(h.Price-304.0/3) > 0.01 {
		t.Errorf("price = %v, want nightly 304/3", h.Price)
	}
	if h.Currency != "EUR" {
		t.Errorf("currency = %q", h.Currency)
	}
	if h.ReviewCount != 108 {
		t.Errorf("review_count = %d, want 108", h.ReviewCount)
	}
	if math.Abs(h.Rating-9.64) > 0.001 {
		t.Errorf("rating = %v, want 4.82 on a 10 scale", h.Rating)
	}
	if h.Lat == 0 || h.Lon == 0 {
		t.Errorf("coordinates missing: %v,%v", h.Lat, h.Lon)
	}
	// The discounted row (price inside orderedComponents) and the recorded
	// price sources must carry nightly amounts too: the headline is read back
	// from the source later.
	if d := hotels[0]; math.Abs(d.Price-255.0/3) > 0.01 || len(d.Sources) != 1 || math.Abs(d.Sources[0].Price-255.0/3) > 0.01 {
		t.Errorf("discounted listing price %v, sources %+v; want nightly 255/3 in both", d.Price, d.Sources)
	}
	if len(h.Sources) != 1 || h.Sources[0].BookingURL != h.BookingURL {
		t.Errorf("source = %+v, want the room URL recorded", h.Sources)
	}

	mu.Lock()
	defer mu.Unlock()
	// Only search-page requests; listing-page enrichment hits /rooms/.
	var searchQueries []string
	for i, p := range paths {
		if strings.HasPrefix(p, "/s/") {
			searchQueries = append(searchQueries, queries[i])
		}
	}
	if len(searchQueries) != 2 {
		t.Fatalf("got %d search requests, want page one plus one cursor page", len(searchQueries))
	}
	if !strings.Contains(searchQueries[1], "cursor=eyJzZyI6") {
		t.Errorf("second search request %q lacks the fixture's second cursor", searchQueries[1])
	}
	if paths[0] != "/s/Lisbon--Portugal/homes" {
		t.Errorf("path = %q, want /s/Lisbon--Portugal/homes", paths[0])
	}
	for _, want := range []string{"checkin=2027-02-10", "checkout=2027-02-13", "adults=2", "currency=EUR",
		"ne_lat=38.950000", "sw_lng=-9.500000"} {
		if !strings.Contains(queries[0], want) {
			t.Errorf("first query %q lacks %q", queries[0], want)
		}
	}
	if strings.Contains(queries[0], "cursor=") {
		t.Errorf("first page must not send a cursor: %q", queries[0])
	}
}

func TestPaginationFollowsCursorsUpToCap(t *testing.T) {
	var mu sync.Mutex
	var cursors []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c := r.URL.Query().Get("cursor")
		mu.Lock()
		cursors = append(cursors, c)
		mu.Unlock()
		id := "p0"
		if c != "" {
			id = "p-" + c
		}
		// Page "c2" repeats a listing from page one: it must be dropped.
		if c == "c2" {
			id = "p0"
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"items":   []any{map[string]any{"id": id, "name": "Stay " + id}},
			"cursors": []any{"c0", "c1", "c2", "c3", "c4"},
		})
	}))
	defer srv.Close()

	cfg := &ProviderConfig{
		ID: "paged", Name: "Paged", Category: "hotels", Method: "GET",
		Endpoint:    srv.URL + "/search",
		QueryParams: map[string]string{"cursor": "${cursor}"},
		ResponseMapping: ResponseMapping{
			ResultsPath:     "items",
			PageCursorsPath: "cursors",
			MaxPages:        3,
			Fields:          map[string]string{"name": "name", "hotel_id": "id"},
		},
		RateLimit: RateLimitConfig{RequestsPerSecond: 100, Burst: 10},
	}
	hotels, err := NewRuntime(emptyLegacyRegistry(t)).searchProvider(context.Background(), cfg, "X", 1, 1, "2027-01-01", "2027-01-02", "EUR", 1, nil)
	if err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	if got := strings.Join(cursors, ","); got != ",c1,c2" {
		t.Fatalf("cursors sent = %q, want \",c1,c2\" (page one, then two more, capped at 3)", got)
	}
	if len(hotels) != 2 {
		t.Fatalf("got %d listings, want 2 after dropping the duplicate", len(hotels))
	}

	// A caller asking for one page (compound searches) gets exactly one request.
	cursors = nil
	mu.Unlock()
	_, err = NewRuntime(emptyLegacyRegistry(t)).searchProvider(context.Background(), cfg, "X", 1, 1, "2027-01-01", "2027-01-02", "EUR", 1,
		&HotelFilterParams{MaxPages: 1})
	mu.Lock()
	if err != nil || len(cursors) != 1 {
		t.Fatalf("MaxPages 1: %d requests, err %v; want 1", len(cursors), err)
	}

	// With too little of the caller's deadline left, page one is all we fetch.
	cursors = nil
	mu.Unlock()
	short, cancel := context.WithTimeout(context.Background(), followUpPageReserve-time.Second)
	defer cancel()
	got, err := NewRuntime(emptyLegacyRegistry(t)).searchProvider(short, cfg, "X", 1, 1, "2027-01-01", "2027-01-02", "EUR", 1, nil)
	mu.Lock()
	if err != nil || len(cursors) != 1 || len(got) != 1 {
		t.Fatalf("short deadline: %d requests, %d listings, err %v; want 1 and 1", len(cursors), len(got), err)
	}
}

func TestSearchBox(t *testing.T) {
	near := func(a, b float64) bool { return math.Abs(a-b) < 1e-9 }
	// No bounds: today's fixed box.
	b := searchBox(60, 25, nil)
	if !near(b.North, 60.15) || !near(b.South, 59.85) || !near(b.East, 25.15) || !near(b.West, 24.85) {
		t.Errorf("nil bounds = %+v, want ±0.15", b)
	}
	// A big city wider than the fixed box keeps its own extent.
	b = searchBox(48.85, 2.35, &Bounds{South: 48.5, North: 49.2, West: 1.9, East: 2.9})
	if !near(b.South, 48.5) || !near(b.North, 49.2) || !near(b.West, 1.9) || !near(b.East, 2.9) {
		t.Errorf("wide bounds = %+v", b)
	}
	// A tiny village is widened to at least the fixed box.
	b = searchBox(60, 25, &Bounds{South: 59.99, North: 60.01, West: 24.99, East: 25.01})
	if !near(b.North, 60.15) || !near(b.West, 24.85) {
		t.Errorf("tiny bounds = %+v, want at least ±0.15", b)
	}
	// Clamped to the globe.
	b = searchBox(89.95, 179.95, nil)
	if b.North > 90 || b.East > 180 {
		t.Errorf("unclamped box %+v", b)
	}
	// A country-sized hit is capped at ±1° around the centre.
	b = searchBox(46, 2, &Bounds{South: 41, North: 51, West: -5, East: 9})
	if !near(b.South, 45) || !near(b.North, 47) || !near(b.West, 1) || !near(b.East, 3) {
		t.Errorf("country bounds = %+v, want capped at ±1", b)
	}
}

func TestSearchVarsSlugUsesPlaceForNameSearch(t *testing.T) {
	vars, nights := searchVars("Hotel Avenida, Lisbon", 38.7, -9.1, "2027-01-01", "2027-01-04", "EUR", 2,
		&HotelFilterParams{Place: "Lisbon"})
	if vars["${location_slug}"] != "Lisbon" || vars["${location}"] != "Hotel Avenida, Lisbon" || nights != 3 {
		t.Errorf("slug %q, location %q, nights %d", vars["${location_slug}"], vars["${location}"], nights)
	}
}

func TestLocationSlug(t *testing.T) {
	for in, want := range map[string]string{
		"Lisbon, Portugal": "Lisbon--Portugal",
		"New York":         "New-York",
		"São Paulo":        "S%C3%A3o-Paulo",
		"a/b":              "a%2Fb",
	} {
		if got := locationSlug(in); got != want {
			t.Errorf("locationSlug(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestLiveAirbnbBuiltin(t *testing.T) {
	skipIfNoLiveProbes(t)
	data, err := providerDefinitions.ReadFile("definitions/airbnb.json")
	if err != nil {
		t.Fatal(err)
	}
	var cfg ProviderConfig
	if err := json.Unmarshal(data, &cfg); err != nil {
		t.Fatal(err)
	}
	hotels, err := NewRuntime(emptyLegacyRegistry(t)).searchProvider(context.Background(), &cfg, "Lisbon, Portugal", 38.72, -9.14,
		time.Now().AddDate(0, 0, 45).Format("2006-01-02"), time.Now().AddDate(0, 0, 48).Format("2006-01-02"), "EUR", 2, nil)
	if err != nil {
		testutil.SkipIfTransient(t, err)
		t.Fatalf("live airbnb: %v", err)
	}
	if len(hotels) == 0 || hotels[0].HotelID == "" || hotels[0].Price <= 0 {
		t.Fatalf("live airbnb returned unusable results: %+v", hotels)
	}
}

// emptyLegacyRegistry gives searchProvider a registry that holds no saved
// configs, so it runs the config the test passes instead of reloading one.
func emptyLegacyRegistry(t *testing.T) *Registry {
	t.Helper()
	reg, err := NewRegistryAt(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return reg
}
