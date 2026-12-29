package ground

import (
	"context"
	"errors"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/cache"
	"github.com/MikkoParkkola/trvl/internal/credits"
	"github.com/MikkoParkkola/trvl/internal/models"
)

// baolauStubLookup answers the place lookup from a fixed table and counts how
// often it was asked, so a gate test can prove a lookup was never made.
func baolauStubLookup(t *testing.T, places map[string]baolauPlace) *[]string {
	t.Helper()
	var asked []string
	orig := baolauPlaceLookup
	baolauPlaceLookup = func(_ context.Context, name string) (baolauPlace, error) {
		asked = append(asked, name)
		if p, ok := places[name]; ok {
			return p, nil
		}
		return baolauPlace{}, errors.New("no such place")
	}
	t.Cleanup(func() { baolauPlaceLookup = orig })
	return &asked
}

func TestBaolauGateAsksOnlyPlausiblePairsInTheRegion(t *testing.T) {
	asked := baolauStubLookup(t, map[string]baolauPlace{
		"Kyoto":     {Country: "JP", City: "Kyoto"},
		"Ayutthaya": {Country: "TH", City: "Ayutthaya"},
		"Suzhou":    {Country: "CN", City: "Suzhou"},
		"Paris Rd":  {Country: "FR", City: "Paris"},
		"Nameless":  {Country: "", City: "x"},
	})
	cases := []struct {
		from, to    string
		ok          bool
		lookups     int
		notServed   bool
		lookupError bool
	}{
		{"Hanoi", "Ho Chi Minh City", true, 0, false, false},
		{"Tokyo", "Kyoto", true, 1, false, false},
		{"Bangkok", "Ayutthaya", true, 1, false, false},
		{"Bangkok", "Phnom Penh", true, 0, false, false},
		{"Shanghai", "Suzhou", true, 1, false, false},
		{"Beijing", "Tokyo", false, 0, true, false},
		{"Helsinki", "Tokyo", false, 0, true, false},
		{"Prague", "Paris", false, 0, true, false},
		{"Hanoi", "Paris Rd", false, 1, true, false},
		{"Tokyo", "1-2-3 Chiyoda, Tokyo", false, 0, true, false},
		{"Tokyo", "Atlantis", false, 1, false, true},
		{"Tokyo", "Nameless", false, 1, false, true},
	}
	for _, c := range cases {
		*asked = nil
		_, _, err := baolauGate(context.Background(), c.from, c.to)
		if (err == nil) != c.ok {
			t.Errorf("%s -> %s: err = %v, want ok=%v", c.from, c.to, err, c.ok)
		}
		if c.notServed && !errors.Is(err, models.ErrNotApplicable) {
			t.Errorf("%s -> %s: err = %v, want not applicable", c.from, c.to, err)
		}
		if c.lookupError && (!errors.Is(err, errPlaceLookup) || errors.Is(err, models.ErrNotApplicable)) {
			t.Errorf("%s -> %s: err = %v, a failed lookup is unanswered, never 'not served'", c.from, c.to, err)
		}
		if len(*asked) != c.lookups {
			t.Errorf("%s -> %s: %d lookups %v, want %d", c.from, c.to, len(*asked), *asked, c.lookups)
		}
	}
}

func TestBaolauTableCityDropsTheDistrict(t *testing.T) {
	if p, ok := baolauTablePlace("Lampang"); !ok || p.Country != "TH" || p.City != "Lampang" {
		t.Errorf("Lampang, whose row names no town = %+v, %v", p, ok)
	}
	if p, ok := baolauTablePlace("Hanoi"); !ok || p.Country != "VN" || p.City != "Hanoi" {
		t.Errorf("Hanoi = %+v %v, want VN Hanoi (no district in brackets)", p, ok)
	}
}

func TestBaolauReceivesCityNamesNotTheTypedText(t *testing.T) {
	f := &baolauFake{}
	useBaolauFake(t, f)
	baolauStubLookup(t, map[string]baolauPlace{"kyoto central": {Country: "JP", City: "Kyoto"}})
	_, _ = SearchBaolau(context.Background(), "tokyo", "kyoto central", baolauTestDate, SearchOptions{Currency: "USD"})
	a := f.args(0)
	if a["origin"] != "Tokyo" || a["destination"] != "Kyoto" {
		t.Errorf("sent %v, want the table's and the lookup's city names", a)
	}
}

func TestBaolauLaunchNeedsTheNameAndNotAPrefetch(t *testing.T) {
	named := SearchOptions{Providers: []string{"baolau"}}
	if !baolauLaunch(context.Background(), named) {
		t.Error("a search naming baolau must launch it")
	}
	for name, o := range map[string]SearchOptions{
		"default":  {},
		"others":   {Providers: []string{"flixbus"}},
		"excluded": {Providers: []string{"baolau"}, ExcludeProviders: []string{"baolau"}},
	} {
		if baolauLaunch(context.Background(), o) {
			t.Errorf("%s search launched baolau", name)
		}
	}
	prefetch := context.WithValue(context.Background(), groundPrefetchCtxKey{}, struct{}{})
	if baolauLaunch(prefetch, named) {
		t.Error("a speculative prefetch must never spend a Baolau call")
	}
}

func TestSearchByNameBaolauOutOfRegionSendsNothingAndInRegionCreditsTheSource(t *testing.T) {
	f := &baolauFake{}
	useBaolauFake(t, f)
	// A cache of its own, so a repeated run never answers from the last one.
	origCache := groundCache
	groundCache = cache.New()
	t.Cleanup(func() { groundCache = origCache })
	opts := SearchOptions{Providers: []string{"baolau"}, Currency: "USD", NoHacks: true}
	res, err := SearchByName(context.Background(), "Prague", "Paris", baolauTestDate, opts)
	if err != nil || f.count() != 0 {
		t.Fatalf("out of region: err %v, requests %d; want none", err, f.count())
	}
	if len(res.ProviderStatuses) != 1 || res.ProviderStatuses[0].Reason != models.ReasonRouteNotServed {
		t.Errorf("statuses = %+v, want one route_not_served row", res.ProviderStatuses)
	}

	ctx, c := credits.WithCollector(context.Background())
	res, err = SearchByName(ctx, "Hue", "Hoi An", baolauTestDate, opts)
	if err != nil || f.count() != 1 || len(res.Routes) == 0 {
		t.Fatalf("in region: err %v, requests %d, routes %d", err, f.count(), len(res.Routes))
	}
	if c.Line() != credits.Line(credits.Baolau) {
		t.Errorf("credit line = %q", c.Line())
	}
	ctx2, c2 := credits.WithCollector(context.Background())
	if _, err = SearchByName(ctx2, "Hue", "Hoi An", baolauTestDate, opts); err != nil || f.count() != 1 {
		t.Fatalf("cached search: err %v, requests %d; want the cache to answer", err, f.count())
	}
	if c2.Line() != credits.Line(credits.Baolau) {
		t.Errorf("a cached result must still carry the credit, got %q", c2.Line())
	}
}
