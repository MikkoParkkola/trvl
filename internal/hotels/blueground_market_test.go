package hotels

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"sync"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/models"
)

// pathRecorder is a stand-in Blueground site: it notes each path asked for
// and serves a 404 for everything, so a test sees which page trvl would open.
type pathRecorder struct {
	mu    sync.Mutex
	paths []string
}

func (p *pathRecorder) serve(t *testing.T) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		p.mu.Lock()
		p.paths = append(p.paths, r.URL.Path)
		p.mu.Unlock()
		http.NotFound(rw, r)
	}))
	t.Cleanup(srv.Close)
	keepEnabled, keepURL, keepClient := bluegroundEnabled, bluegroundBaseURL, bluegroundClient
	bluegroundEnabled, bluegroundBaseURL, bluegroundClient = true, srv.URL, srv.Client()
	t.Cleanup(func() { bluegroundEnabled, bluegroundBaseURL, bluegroundClient = keepEnabled, keepURL, keepClient })
}

func (p *pathRecorder) asked() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]string(nil), p.paths...)
}

// A known market opens its canonical page whatever form the user typed.
func TestBluegroundMarketSlugs(t *testing.T) {
	want := map[string]string{
		"Athens":                              "furnished-apartments-athens-greece",
		"Athens, Greece":                      "furnished-apartments-athens-greece",
		"Paris":                               "furnished-apartments-paris-fr",
		"Paris, France":                       "furnished-apartments-paris-fr",
		"Austin, TX":                          "furnished-apartments-austin-tx",
		"Austin, Texas, USA":                  "furnished-apartments-austin-tx",
		"Zürich":                              "furnished-apartments-zurich-ch",
		"New York City":                       "furnished-apartments-new-york-usa",
		"San Francisco":                       "furnished-apartments-san-francisco-bay-area-usa",
		"Washington, DC":                      "furnished-apartments-washington-dc-usa",
		"Washington, D.C.":                    "furnished-apartments-washington-dc-usa",
		"DC":                                  "furnished-apartments-washington-dc-usa",
		"New York, N.Y., U.S.A.":              "furnished-apartments-new-york-usa",
		"Tokyo, Japan":                        "furnished-apartments-tokyo",
		"Tokyo, Tokyo, Japan":                 "furnished-apartments-tokyo",
		"Prague, Hlavní město Praha, Czechia": "furnished-apartments-prague-cz",
		"Tel Aviv, Tel Aviv-Yafo, Israel":     "furnished-apartments-tel-aviv-israel",
		"Paris, Île-de-France, France":        "furnished-apartments-paris-fr",
		"Tel Aviv":                            "furnished-apartments-tel-aviv-israel",
	}
	for in, slug := range want {
		got, ok := bluegroundSlug(in)
		if !ok || got != slug {
			t.Errorf("bluegroundSlug(%q) = %q, %v; want %q", in, got, ok, slug)
		}
	}
}

// TestBluegroundTokenSpellsOutLetters pins the tokens Blueground builds from
// letters that carry no separable accent, and from a precomposed ø with an
// acute. It guards the move to the shared preferences.Fold (MIK-11555): the
// tokens are the same with the old local fold and the shared one.
func TestBluegroundTokenSpellsOutLetters(t *testing.T) {
	for in, want := range map[string]string{
		"Łódź":    "lodz",
		"Tromsø":  "tromso",
		"Straße":  "strasse",
		"Tǿkyo":   "tokyo",
		" ZÜRICH": "zurich",
	} {
		if got := bluegroundToken(in); got != want {
			t.Errorf("bluegroundToken(%q) = %q, want %q", in, got, want)
		}
	}
}

// Every market slug is a plain lowercase page name, so a typo in the table
// cannot slip in punctuation or spaces.
func TestBluegroundMarketTableWellFormed(t *testing.T) {
	shape := regexp.MustCompile(`^furnished-apartments-[a-z]+(-[a-z]+)*$`)
	if len(bluegroundMarkets) != 22 {
		t.Errorf("%d markets, want the 22 in Blueground's sitemap", len(bluegroundMarkets))
	}
	for city, m := range bluegroundMarkets {
		if !shape.MatchString(m.slug) {
			t.Errorf("market %q has malformed slug %q", city, m.slug)
		}
	}
}

// A qualifier naming somewhere else, or one with no Latin letters to compare,
// means another place of the same name; a city outside the table is not one
// of Blueground's markets.
func TestBluegroundSlugRejectsOtherPlaces(t *testing.T) {
	for _, in := range []string{"Paris, Texas", "Athens, Georgia", "Vienna, Virginia", "Paris, Ontario, Canada", "Paris, Ontario", "Tel Aviv, Tel Aviv-Yafo, USA", "Paris, テキサス", "Barcelona", "Lisbon, Portugal", ""} {
		if got, ok := bluegroundSlug(in); ok {
			t.Errorf("bluegroundSlug(%q) = %q, want no Blueground market", in, got)
		}
	}
}

// A place Blueground does not serve reads as skipped / city not served and
// costs no request.
func TestSearchBluegroundUnservedCityIsNotServed(t *testing.T) {
	for _, place := range []string{"Paris, Texas", "Barcelona"} {
		var site pathRecorder
		site.serve(t)
		_, err := SearchBlueground(context.Background(), place, HotelSearchOptions{})
		if !errors.Is(err, models.ErrNotApplicable) {
			t.Fatalf("%s: err = %v, want ErrNotApplicable", place, err)
		}
		if got := site.asked(); len(got) != 0 {
			t.Errorf("%s: requested %v for a city Blueground does not serve", place, got)
		}
		st := hotelProviderStatusFromError("blueground", "Blueground", err)
		if st.Status != models.StatusSkipped || st.Reason != models.ReasonCityNotServed {
			t.Errorf("%s: status %q reason %q, want skipped / city not served", place, st.Status, st.Reason)
		}
	}
}

// A 404 on one of the 22 market pages stays an unexpected-status failure,
// never "not served": the city is a known market, so something is wrong.
func TestSearchBluegroundMarketPage404Fails(t *testing.T) {
	var site pathRecorder
	site.serve(t)
	_, err := SearchBlueground(context.Background(), "Athens", HotelSearchOptions{})
	if err == nil || errors.Is(err, models.ErrNotApplicable) || !strings.Contains(err.Error(), "404") {
		t.Fatalf("err = %v, want an unexpected-status 404 failure, not ErrNotApplicable", err)
	}
	if got := site.asked(); len(got) != 1 || got[0] != "/furnished-apartments-athens-greece" {
		t.Errorf("requested %v, want the Athens market page once", got)
	}
}
