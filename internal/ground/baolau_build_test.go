package ground

import (
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/MikkoParkkola/trvl/internal/breaker"
	"github.com/MikkoParkkola/trvl/internal/models"
)

var baolauTestNow = time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)

func baolauParseInvented(t *testing.T) *baolauAnswer {
	t.Helper()
	var a baolauAnswer
	if err := json.Unmarshal(baolauInventedJSON(), &a); err != nil {
		t.Fatal(err)
	}
	return &a
}

func baolauByTime(routes []models.GroundRoute, depart string) *models.GroundRoute {
	for i := range routes {
		if routes[i].Departure.Time == depart {
			return &routes[i]
		}
	}
	return nil
}

func TestBaolauBuildDropsPlaneDeparturesAndKeepsTheRest(t *testing.T) {
	routes := baolauBuild(baolauParseInvented(t), baolauTestNow)
	if len(routes) != 5 {
		t.Fatalf("got %d routes, want 5 (the plane departure is dropped)", len(routes))
	}
	for _, r := range routes {
		if r.Provider != "baolau" {
			t.Errorf("provider = %q, want baolau", r.Provider)
		}
		if r.BookingURL != baolauTestPageURL || r.BookingURLKind != models.BookingURLSearch {
			t.Errorf("booking = %q kind %q, want the page url as a search link", r.BookingURL, r.BookingURLKind)
		}
	}
}

func TestBaolauFreshFareIsEstimatedNeverLive(t *testing.T) {
	routes := baolauBuild(baolauParseInvented(t), baolauTestNow)
	bus := baolauByTime(routes, "2027-02-10T05:30:00")
	if bus == nil {
		t.Fatal("bus route missing; times must be the naive T form with no offset")
	}
	if bus.Price != 7.5 || bus.Currency != "USD" || bus.PriceProvenance != models.PriceEstimated {
		t.Errorf("price = %v %s %q, want 7.5 USD estimated", bus.Price, bus.Currency, bus.PriceProvenance)
	}
	if bus.Type != "bus" || bus.Duration != 160 || bus.Transfers != 0 {
		t.Errorf("type/duration/transfers = %q %d %d", bus.Type, bus.Duration, bus.Transfers)
	}
	if bus.Departure.Station != "Riverside Hue Depot" || bus.Arrival.Time != "2027-02-10T08:10:00" {
		t.Errorf("stops = %+v -> %+v", bus.Departure, bus.Arrival)
	}
	if bus.PriceCheckedAt == "" || !strings.HasPrefix(bus.PriceCheckedAt, "2026-12-22") {
		t.Errorf("the price check time must be on the row, price_checked_at = %q", bus.PriceCheckedAt)
	}
	if len(bus.Amenities) != 0 {
		t.Errorf("amenities are for things like wifi, got %v", bus.Amenities)
	}
	for _, r := range routes {
		if r.PriceProvenance == models.PriceLive {
			t.Errorf("route at %s is labelled live; Baolau's prices are not live quotes", r.Departure.Time)
		}
	}
}

func TestBaolauDirectTripKeepsItsOperatorOnTheLeg(t *testing.T) {
	// The convention of the other ground sources (European Sleeper, FlixBus):
	// a direct trip has one leg, and the leg's provider is the operator.
	r := baolauByTime(baolauBuild(baolauParseInvented(t), baolauTestNow), "2027-02-10T05:30:00")
	if r == nil || len(r.Legs) != 1 || r.Legs[0].Provider != "Riverside Coaches" || r.Legs[0].Type != "bus" {
		t.Fatalf("direct route legs = %+v, want one bus leg operated by Riverside Coaches", r)
	}
	if r.Provider != "baolau" {
		t.Errorf("route provider = %q, want baolau", r.Provider)
	}
}

func TestBaolauTwoLegTripIsMixedWithOneTransfer(t *testing.T) {
	r := baolauByTime(baolauBuild(baolauParseInvented(t), baolauTestNow), "2027-02-10T12:00:00")
	if r == nil || r.Type != "mixed" || r.Transfers != 1 || len(r.Legs) != 2 || r.Price != 9 {
		t.Fatalf("two-leg route = %+v", r)
	}
	if r.Legs[0].Type != "train" || r.Legs[1].Type != "bus" {
		t.Errorf("leg types = %q, %q", r.Legs[0].Type, r.Legs[1].Type)
	}
}

func TestBaolauStaleOrMissingPriceIsScheduleOnly(t *testing.T) {
	routes := baolauBuild(baolauParseInvented(t), baolauTestNow)
	for _, depart := range []string{"2027-02-10T14:00:00", "2027-02-10T18:00:00"} {
		r := baolauByTime(routes, depart)
		if r == nil {
			t.Fatalf("route %s missing", depart)
		}
		if depart == "2027-02-10T14:00:00" {
			// Checked 2026-12-01, 22 days before the clock: still fresh.
			if r.Price != 6 {
				t.Errorf("a 22-day-old check must still be priced, got %v", r.Price)
			}
			continue
		}
		if r.Price != 0 || r.PriceProvenance != "" || r.Currency == "" {
			t.Errorf("sold-out route = %v %q, want schedule-only", r.Price, r.PriceProvenance)
		}
	}
	later := baolauTestNow.AddDate(0, 0, 40)
	stale := baolauByTime(baolauBuild(baolauParseInvented(t), later), "2027-02-10T14:00:00")
	if stale == nil || stale.Price != 0 || stale.PriceProvenance != "" {
		t.Errorf("a price checked 62 days earlier must not show as a price: %+v", stale)
	}
}

func TestBaolauSanitizeURL(t *testing.T) {
	cases := map[string]bool{
		"https://www.baolau.com/en/s/a/b/all/2027-02-10": true,
		"https://baolau.com/x":                           true,
		"http://www.baolau.com/x":                        false,
		"https://baolau.com.evil.example/x":              false,
		"https://evilbaolau.com/x":                       false,
		"javascript:alert(1)":                            false,
		"":                                               false,
	}
	for in, want := range cases {
		if got := baolauSanitizeURL(in) != ""; got != want {
			t.Errorf("baolauSanitizeURL(%q) kept = %v, want %v", in, got, want)
		}
	}
}

func TestBaolauNotesBecomeProviderHints(t *testing.T) {
	a := baolauParseInvented(t)
	notice := baolauNotice(a, len(baolauBuild(a, baolauTestNow)))
	var pn *models.ProviderNotice
	if !errors.As(notice, &pn) || !strings.Contains(pn.FixHint, "25 of 51") {
		t.Fatalf("a shortened list must say so in the hint, got %v", notice)
	}
	empty := &baolauAnswer{PageURL: baolauTestPageURL, Note: "nothing on file"}
	e := baolauNotice(empty, 0)
	var nd *baolauNoData
	if !errors.As(e, &nd) || !strings.Contains(nd.hint, baolauTestPageURL) {
		t.Fatalf("an empty answer must carry the page link, got %v", e)
	}
}

func TestBaolauEmptyAnswerIsCheckedNoHitWithLinkAndNotCached(t *testing.T) {
	results := make(chan providerResult, 1)
	results <- providerResult{name: "baolau", err: baolauNotice(&baolauAnswer{PageURL: baolauTestPageURL}, 0)}
	close(results)
	_, failures, statuses := collectGroundResults(results)
	if len(failures) != 0 || len(statuses) != 1 {
		t.Fatalf("failures %v statuses %v", failures, statuses)
	}
	st := statuses[0]
	if st.Status != models.StatusCheckedNoHit || !strings.Contains(st.FixHint, baolauTestPageURL) || st.Error != "" {
		t.Errorf("row = %+v", st)
	}
	if allNotServed(statuses) {
		t.Error("an empty day is not 'no service' and must never reach the negative cache")
	}
}

func TestBaolauEmptyDayNeverTripsTheBreaker(t *testing.T) {
	orig := groundBreaker
	groundBreaker = breaker.New()
	t.Cleanup(func() { groundBreaker = orig })
	for i := 0; i < breaker.DefaultThreshold+1; i++ {
		var wg sync.WaitGroup
		results := make(chan providerResult, 1)
		launchProvider(&wg, results, "baolau", func() ([]models.GroundRoute, error) {
			return nil, baolauNotice(&baolauAnswer{PageURL: baolauTestPageURL}, 0)
		})
		wg.Wait()
		<-results
	}
	if groundBreaker.Tripped("baolau") {
		t.Fatal("an empty day is a healthy answer and must not trip the breaker")
	}
}
