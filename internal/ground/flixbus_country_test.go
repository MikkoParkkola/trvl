package ground

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/MikkoParkkola/trvl/internal/models"
	"golang.org/x/time/rate"
)

func flixItems(t *testing.T, kv ...string) []flixbusAutocompleteItem {
	t.Helper()
	var out []flixbusAutocompleteItem
	for i := 0; i+2 < len(kv); i += 3 {
		out = append(out, flixbusAutocompleteItem{ID: kv[i], Name: kv[i+1], Country: kv[i+2], IsFlixbusCity: true})
	}
	return out
}

// TestSearchFlixBusByName_DestinationCountryMissIsNotApplicable is the same
// rule on the destination side: the origin resolves, the destination country
// has no such city, and no route search is sent.
func TestSearchFlixBusByName_DestinationCountryMissIsNotApplicable(t *testing.T) {
	stub := withFlixBusAutocomplete(t, flixItems(t, "1", "Berlin", "de", "2", "Paris", "fr"))
	_, err := searchFlixBusByName(context.Background(), "Berlin", "Paris, US", "2026-07-15", SearchOptions{})
	if !errors.Is(err, models.ErrNotApplicable) {
		t.Fatalf("err = %v, want ErrNotApplicable", err)
	}
	if _, searches := stub.snapshot(); len(searches) != 0 {
		t.Errorf("route searches sent for an unserved pair: %v", searches)
	}
}

// TestHasNamePrefix_UnicodeCaseAndWordEnd pins that the prefix compare folds
// case the way exact matching does (Greek final sigma), and ends at a word.
func TestHasNamePrefix_UnicodeCaseAndWordEnd(t *testing.T) {
	for _, c := range []struct {
		name, prefix string
		want         bool
	}{
		{"Λαρισσας Terminal", "ΛΑΡΙΣΣΑΣ", true},
		{"Cambridge,ON", "cambridge", true},
		{"Paris Beauvais", "PARIS", true},
		{"Parisot", "Paris", false},
		{"Paris", "Paris", false}, // no word end: an exact name, matched elsewhere
		{"Paris Beauvais", "", false},
	} {
		if got := hasNamePrefix(c.name, c.prefix, sameSpelling); got != c.want {
			t.Errorf("hasNamePrefix(%q, %q) = %v, want %v", c.name, c.prefix, got, c.want)
		}
	}
}

func TestStripTerminalLabel(t *testing.T) {
	for in, want := range map[string]string{
		"Leipzig Hbf":                   "Leipzig",
		"leipzig HBF":                   "leipzig",
		"Frankfurt (Main) Hauptbahnhof": "Frankfurt",
		"Hamburg Central Station":       "Hamburg",
		"Munich Central Train Station":  "Munich",
		"Praha ZOB":                     "Praha",
		"Berlin Busbahnhof":             "Berlin",
		"Leipzig (FlixTrain)":           "Leipzig",
		"Leipzig (bus station)":         "Leipzig",
		"Berlin":                        "Berlin",
		"Hbf":                           "Hbf",
		"Paris Beauvais":                "Paris Beauvais",
		"Washington, D.C.":              "Washington, D.C.",
	} {
		if got := stripTerminalLabel(in); got != want {
			t.Errorf("stripTerminalLabel(%q) = %q, want %q", in, got, want)
		}
	}
}

// TestSearchFlixBusByName_TerminalLabelAsksForTheCity pins the whole path:
// autocomplete is asked for "Leipzig", never "Leipzig Hbf", and the route
// search gets Leipzig's id for the origin.
func TestSearchFlixBusByName_TerminalLabelAsksForTheCity(t *testing.T) {
	stub := withFlixBusAutocomplete(t, flixItems(t, "1", "Berlin", "de", "2", "Leipzig", "de"))
	if _, err := searchFlixBusByName(context.Background(), "Leipzig Hbf", "Berlin", "2026-07-15", SearchOptions{}); err != nil {
		t.Fatalf("searchFlixBusByName: %v", err)
	}
	queries, searches := stub.snapshot()
	if len(queries) < 2 || queries[0] != "Leipzig" {
		t.Errorf("autocomplete queries = %q, want the first to be Leipzig", queries)
	}
	if len(searches) != 1 || searches[0] != [2]string{"2", "1"} {
		t.Errorf("route searches = %v, want one search 2 -> 1", searches)
	}
}

// TestSearchFlixBusByName_CountryWithoutThatCityIsNotApplicable pins that a
// requested country with no such city is a healthy no-match: no route search
// is sent, and the error is ErrNotApplicable, not a guess in another country.
func TestSearchFlixBusByName_CountryWithoutThatCityIsNotApplicable(t *testing.T) {
	stub := withFlixBusAutocomplete(t, flixItems(t, "1", "Baton Rouge, LA", "us", "2", "Paris", "fr"))
	_, err := searchFlixBusByName(context.Background(), "Paris, US", "Berlin", "2026-07-15", SearchOptions{})
	if !errors.Is(err, models.ErrNotApplicable) {
		t.Fatalf("err = %v, want ErrNotApplicable", err)
	}
	if _, searches := stub.snapshot(); len(searches) != 0 {
		t.Errorf("route searches sent for an unserved pair: %v", searches)
	}
}

// TestNegCache_NeitherCountryMissNorPickedPairIsCached pins the negative-cache
// rule: a "City, CC" query whose country has no such city is not-applicable
// for this search but proves nothing about the pair (FlixBus autocomplete
// returns a short, padded page), so it is not cached; neither is a picked pair
// that simply had no trips on the date. The status reads city_not_served.
func TestNegCache_NeitherCountryMissNorPickedPairIsCached(t *testing.T) {
	freshNegCache(t)
	isolateGroundBreaker(t)
	withFlixBusAutocomplete(t, flixItems(t, "1", "Paris Beauvais", "fr", "2", "Paris", "fr"))

	res, missKey := runCoreCached(t, "Paris, US", "Berlin", "flixbus")
	if groundNegCache.Seen(missKey) {
		t.Error("a country miss must not be written to the negative cache")
	}
	st := statusByID(res.ProviderStatuses)["flixbus"]
	if st.Status != models.StatusSkipped || st.Reason != models.ReasonCityNotServed {
		t.Errorf("country-miss row = %+v, want skipped with reason %q", st, models.ReasonCityNotServed)
	}
	_, pickedKey := runCoreCached(t, "Paris", "Berlin", "flixbus")
	if groundNegCache.Seen(pickedKey) {
		t.Error("a picked pair with no trips is an empty answer, must not be cached as not served")
	}
}

// TestSearchRegioJetByName_StaysOnFirstHit pins that the FlixBus pick does not
// touch RegioJet: with a partial-name hit listed before the exact name,
// RegioJet still searches the first hit, with no error.
func TestSearchRegioJetByName_StaysOnFirstHit(t *testing.T) {
	var mu sync.Mutex
	var fromIDs []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.Contains(r.URL.Path, "/consts/locations"):
			_ = json.NewEncoder(w).Encode([]regiojetCountry{{Country: "Czechia", Code: "CZ", Cities: []regiojetCityRaw{
				{ID: 1, Name: "Praha Letiste"}, {ID: 2, Name: "Praha"},
			}}})
		case strings.Contains(r.URL.Path, "/routes/search/"):
			mu.Lock()
			fromIDs = append(fromIDs, r.URL.Query().Get("fromLocationId"))
			mu.Unlock()
			_, _ = w.Write([]byte(`{"routes":[]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	origClient, origLimiter := httpClient, regiojetLimiter
	httpClient = &http.Client{Transport: &urlRewriter{base: srv.URL}, Timeout: 5 * time.Second}
	regiojetLimiter = rate.NewLimiter(rate.Limit(1000), 1)
	regiojetLocationCacheMu.Lock()
	origCache := regiojetLocationCache
	regiojetLocationCache = nil
	regiojetLocationCacheMu.Unlock()
	t.Cleanup(func() {
		srv.Close()
		httpClient, regiojetLimiter = origClient, origLimiter
		regiojetLocationCacheMu.Lock()
		regiojetLocationCache = origCache
		regiojetLocationCacheMu.Unlock()
	})

	if _, err := searchRegioJetByName(context.Background(), "Praha", "Praha", "2026-07-15", SearchOptions{}); err != nil {
		t.Fatalf("searchRegioJetByName: %v", err)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(fromIDs) != 1 || fromIDs[0] != "1" {
		t.Errorf("RegioJet searched from %v, want the first hit [1]", fromIDs)
	}
}

// TestFlixBusPickedCities_LiveFixtures runs the picker over real FlixBus
// autocomplete answers saved on 2026-12-10 (order, ids and countries as served).
func TestFlixBusPickedCities_LiveFixtures(t *testing.T) {
	for _, c := range []struct{ file, query, wantID string }{
		{"paris", "Paris", "40de8964-8646-11e6-9066-549f350fcb0c"},
		{"paris", "Paris, FR", "40de8964-8646-11e6-9066-549f350fcb0c"},
		{"valencia", "Valencia", "fe6bf6e1-6198-4eec-8843-ab6001133840"},
		{"cambridge", "Cambridge", "3665c7fe-fc24-4b50-9b52-2187944b362c"},
		{"cambridge", "Cambridge, CA", "19d976e8-ec59-4916-a271-14e6d8208fd6"},
		{"washington", "Washington", "adcc1f7d-3bfe-471d-9946-28253814a09b"},
		{"washington", "Washington, GA, US", "82f13b02-956b-4981-8fe1-d3e070f506c1"},
		{"paris", "Paris, US", ""},
		// Terminal labels: the live answer for "Leipzig Hbf" and "Hamburg Hbf"
		// led with Berlin once the non-city stop was filtered out.
		{"leipzig-hbf", "Leipzig Hbf", "40d917f9-8646-11e6-9066-549f350fcb0c"},
		{"hamburg-hbf", "Hamburg Hbf", "40d91e53-8646-11e6-9066-549f350fcb0c"},
		{"berlin-hbf", "Berlin Hbf", "40d8f682-8646-11e6-9066-549f350fcb0c"},
		{"frankfurt-hauptbahnhof", "Frankfurt (Main) Hauptbahnhof", "40d90407-8646-11e6-9066-549f350fcb0c"},
		{"dresden-hbf", "Dresden Hbf", "40db219f-8646-11e6-9066-549f350fcb0c"},
	} {
		raw, err := os.ReadFile("testdata/flixbus_autocomplete_2026-12-10_" + c.file + ".json")
		if err != nil {
			t.Fatal(err)
		}
		var items []flixbusAutocompleteItem
		if err := json.Unmarshal(raw, &items); err != nil {
			t.Fatal(err)
		}
		withFlixBusAutocomplete(t, items)
		cities, err := flixBusPickedCities(context.Background(), c.query)
		if c.wantID == "" {
			if !errors.Is(err, models.ErrNotApplicable) || len(cities) != 0 {
				t.Errorf("%s over the %s fixture: %d cities, err %v; want no city and a not-applicable error", c.query, c.file, len(cities), err)
			}
			continue
		}
		if err != nil || len(cities) != 1 {
			t.Fatalf("%s: %d cities, err %v; want exactly the picked city", c.query, len(cities), err)
		}
		if got := cities[0].ID; got != c.wantID {
			t.Errorf("%s over the %s fixture picked %q, want %q", c.query, c.file, got, c.wantID)
		}
	}
}
