package hotels

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
)

// TestResolveAgodaCityIDRefusesNonCitySuggestions pins #820. Agoda's suggest
// endpoint answers a place with no city entry with regions (type 14),
// properties (7) and landmarks (12). Sent as a cityId, a region ID searched
// another city entirely (testdata/agoda_citysearch_region_210_as_city.json:
// the Cotswolds' region 210 returned hotels in Rocky Hill, Connecticut), and
// property or area IDs were rejected with HTTP 400. So only a city suggestion
// resolves; anything else is "no city suggestion", and no search is posted.
func TestResolveAgodaCityIDRefusesNonCitySuggestions(t *testing.T) {
	for _, fixture := range []string{"agoda_suggest_no_city.json", "agoda_suggest_region_only.json"} {
		t.Run(fixture, func(t *testing.T) {
			body, err := os.ReadFile("testdata/" + fixture)
			if err != nil {
				t.Fatal(err)
			}
			var sr agodaSuggestResponse
			if err := json.Unmarshal(body, &sr); err != nil {
				t.Fatal(err)
			}
			for _, s := range sr.SuggestionList {
				if s.ObjectTypeID == 5 {
					t.Fatalf("fixture %s has a city suggestion %+v; it must have none", fixture, s)
				}
			}

			var searches atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if strings.HasPrefix(r.URL.Path, "/api/cronos/search/GetUnifiedSuggestResult") {
					_, _ = w.Write(body)
					return
				}
				searches.Add(1)
				http.NotFound(w, r)
			}))
			t.Cleanup(srv.Close)
			origURL, origEnabled := agodaBaseURL, agodaEnabled
			agodaBaseURL, agodaEnabled = srv.URL, true
			t.Cleanup(func() { agodaBaseURL, agodaEnabled = origURL, origEnabled })
			t.Setenv("AGODA_CITY_ID", "")

			id, err := resolveAgodaCityID(context.Background(), "anywhere")
			if err == nil || id != 0 || !strings.Contains(err.Error(), "no city suggestion") {
				t.Fatalf("resolveAgodaCityID = %d, %v; want 0 and a no-city error", id, err)
			}
			_, err = SearchAgoda(context.Background(), "anywhere", HotelSearchOptions{CheckIn: "2027-03-10", CheckOut: "2027-03-12", Currency: "EUR"})
			if err == nil || !strings.Contains(err.Error(), "no city suggestion") {
				t.Fatalf("SearchAgoda error = %v, want the no-city error", err)
			}
			if n := searches.Load(); n != 0 {
				t.Fatalf("citySearch posted %d times with no city resolved", n)
			}
		})
	}
}
