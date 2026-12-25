package trip

import (
	"context"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/flights"
	"github.com/MikkoParkkola/trvl/internal/models"
)

// MIK-11547 part 2: Google's fare for the other legs of a multi-city route.

// googleDesk is a leg search in which Kiwi sells every leg at kiwi and Google
// at google, when the search may ask it. down names legs Google refuses.
type googleDesk struct {
	mu     sync.Mutex
	kiwi   map[string]float64
	google map[string]float64
	down   map[string]bool
	asked  []string // legs Google was asked for, in order
	hook   func(leg string)
}

func (d *googleDesk) install(t *testing.T) {
	t.Helper()
	real := searchLeg
	t.Cleanup(func() { searchLeg = real })
	searchLeg = func(ctx context.Context, from, to, _ string, _ flights.SearchOptions) (*models.FlightSearchResult, error) {
		leg := from + "->" + to
		res := &models.FlightSearchResult{Success: true}
		if p := d.kiwi[leg]; p > 0 {
			res.Flights = append(res.Flights, models.FlightResult{Price: p, Currency: "EUR", Provider: "kiwi"})
		}
		st := models.ProviderStatus{ID: "google_flights", Status: models.StatusSkipped}
		if pageLetOut(ctx, from, to, "2027-07-01") {
			d.mu.Lock()
			d.asked = append(d.asked, leg)
			d.mu.Unlock()
			st.Status = models.StatusOK
			if d.down[leg] {
				st.Status = models.StatusRateLimited
			} else if p := d.google[leg]; p > 0 {
				res.Flights = append(res.Flights, models.FlightResult{Price: p, Currency: "EUR", Provider: "google_flights"})
			}
		}
		res.ProviderStatuses = []models.ProviderStatus{st}
		if d.hook != nil {
			d.hook(leg)
		}
		return res, nil
	}
}

// aRing prices HEL -> BCN -> ROM -> HEL as the cheapest order, so Google
// answers HEL->BCN, the first leg the user named, on the first pass.
func aRing() map[string]float64 {
	return map[string]float64{
		"HEL->BCN": 100, "BCN->ROM": 80, "ROM->HEL": 120,
		"HEL->ROM": 300, "ROM->BCN": 300, "BCN->HEL": 300,
	}
}

var ringOpts = MultiCityOptions{DepartDate: "2027-07-01"}

func optimiseRing(t *testing.T, d *googleDesk) *MultiCityResult {
	t.Helper()
	d.install(t)
	r, err := OptimizeMultiCity(t.Context(), "HEL", []string{"BCN", "ROM"}, ringOpts)
	if err != nil || !r.Success {
		t.Fatalf("no route: %+v, %v", r, err)
	}
	return r
}

func TestAddGoogleFaresAsksTheRestOfTheRouteDearestFirst(t *testing.T) {
	d := &googleDesk{kiwi: aRing(), google: map[string]float64{"HEL->BCN": 90, "ROM->HEL": 70, "BCN->ROM": 95}}
	r := optimiseRing(t, d)
	if !slices.Equal(r.GoogleNotAsked, []string{"BCN->ROM", "ROM->HEL"}) || r.GoogleLegsLeft() != 2 || r.TotalCost != 290 {
		t.Fatalf("first answer: not asked %v, left %d, total %v", r.GoogleNotAsked, r.GoogleLegsLeft(), r.TotalCost)
	}
	r.AddGoogleFares(t.Context(), ringOpts)
	if !slices.Equal(d.asked, []string{"HEL->BCN", "ROM->HEL", "BCN->ROM"}) {
		t.Errorf("Google was asked for %v, want the dearest remaining leg first", d.asked)
	}
	if r.TotalCost != 90+80+70 || !slices.Equal(r.OptimalOrder, []string{"BCN", "ROM"}) || len(r.GoogleNotAsked) != 0 || r.GoogleLegsLeft() != 0 {
		t.Errorf("after Google: total %v, order %v, not asked %v, left %d", r.TotalCost, r.OptimalOrder, r.GoogleNotAsked, r.GoogleLegsLeft())
	}
	var from []string
	for _, s := range r.Segments {
		from = append(from, s.Source)
	}
	// Google's 95 is dearer than Kiwi's 80, so that leg keeps Kiwi's fare.
	if want := []string{"google_flights", "kiwi", "google_flights"}; !slices.Equal(from, want) {
		t.Errorf("fares from %v, want %v", from, want)
	}
}

func TestAddGoogleFaresStopsAtARefusal(t *testing.T) {
	d := &googleDesk{kiwi: aRing(), google: map[string]float64{"HEL->BCN": 90}, down: map[string]bool{"ROM->HEL": true}}
	r := optimiseRing(t, d)
	r.AddGoogleFares(t.Context(), ringOpts)
	if len(d.asked) != 2 {
		t.Errorf("Google was asked for %v; want nothing after the refusal", d.asked)
	}
	if r.TotalCost != 290 || len(r.GoogleNotAsked) != 2 || r.GoogleLegsLeft() != 0 {
		t.Errorf("total %v, not answered %v, left %d; want the first answer kept", r.TotalCost, r.GoogleNotAsked, r.GoogleLegsLeft())
	}
	r.AddGoogleFares(t.Context(), ringOpts)
	if len(d.asked) != 2 {
		t.Errorf("a second call asked Google again: %v", d.asked)
	}
}

func TestAFirstLegGoogleRefusedAsksNoMore(t *testing.T) {
	d := &googleDesk{kiwi: aRing(), down: map[string]bool{"HEL->BCN": true}}
	if r := optimiseRing(t, d); r.GoogleLegsLeft() != 0 || len(r.GoogleNotAsked) != 3 {
		t.Fatalf("left %d, not answered %v; want none left to ask and all three named", r.GoogleLegsLeft(), r.GoogleNotAsked)
	}
}

func TestAddGoogleFaresKeepsTheAnswerWhenInterrupted(t *testing.T) {
	d := &googleDesk{kiwi: aRing(), google: map[string]float64{"HEL->BCN": 90, "ROM->HEL": 70, "BCN->ROM": 10}}
	r := optimiseRing(t, d)
	ctx, stop := context.WithCancel(t.Context())
	d.hook = func(leg string) {
		if leg == "BCN->ROM" {
			stop()
		}
	}
	r.AddGoogleFares(ctx, ringOpts)
	if !r.Success || r.TotalCost != 90+80+70 || !slices.Equal(r.GoogleNotAsked, []string{"BCN->ROM"}) {
		t.Fatalf("total %v, not asked %v; want the leg answered before the interrupt and no more", r.TotalCost, r.GoogleNotAsked)
	}
}

// Seven legs: five pages in all, and the two cheapest stay named as not asked.
func TestAddGoogleFaresStaysWithinFivePages(t *testing.T) {
	cities := strings.Split("BCN ROM PAR LON PRG VIE", " ")
	ring := append(append([]string{"HEL"}, cities...), "HEL")
	d := &googleDesk{kiwi: map[string]float64{}}
	for i := range len(ring) - 1 {
		d.kiwi[ring[i]+"->"+ring[i+1]] = float64(100 - i)
	}
	d.install(t)
	r, err := OptimizeMultiCity(t.Context(), "HEL", cities, ringOpts)
	if err != nil {
		t.Fatal(err)
	}
	r.AddGoogleFares(t.Context(), ringOpts)
	if len(d.asked) != 5 || !slices.Equal(r.GoogleNotAsked, []string{"PRG->VIE", "VIE->HEL"}) {
		t.Fatalf("asked %v, not asked %v; want five pages and the two cheapest legs left", d.asked, r.GoogleNotAsked)
	}
}

// "No fares" from Google is an answer: the next leg may be asked. A failed
// search is none, so the pass stops there.
func TestALegGoogleHasNoFareForIsAnswered(t *testing.T) {
	none := &models.FlightSearchResult{Success: true,
		Flights:          []models.FlightResult{{Price: 100, Currency: "EUR", Provider: "kiwi"}},
		ProviderStatuses: []models.ProviderStatus{{ID: "google_flights", Status: models.StatusCheckedNoHit}},
	}
	p := newLegPrices("EUR")
	p.record("HEL->BCN", none, nil, "EUR", true)
	if !p.google["HEL->BCN"] || p.refused || p.price["HEL->BCN"] != 100 {
		t.Errorf("no fares from Google: answered %v, refused %v, price %v", p.google["HEL->BCN"], p.refused, p.price["HEL->BCN"])
	}
	p.record("BCN->ROM", nil, context.DeadlineExceeded, "EUR", true)
	if p.google["BCN->ROM"] || !p.refused {
		t.Errorf("a failed search: answered %v, refused %v", p.google["BCN->ROM"], p.refused)
	}
}

// With no complete route, the Google pages go to the legs that are missing to
// one, and to nothing else (MIK-11940).
func TestGooglePagesCompleteARoute(t *testing.T) {
	d := &googleDesk{kiwi: aRing(), google: map[string]float64{"HEL->BCN": 100, "BCN->ROM": 90, "ROM->BCN": 95}}
	delete(d.kiwi, "BCN->ROM")
	delete(d.kiwi, "ROM->BCN")
	d.install(t)
	r, err := OptimizeMultiCity(t.Context(), "HEL", []string{"BCN", "ROM"}, ringOpts)
	if err != nil || r.Success {
		t.Fatalf("a route without a fare between the cities: %+v, %v", r, err)
	}
	if got := r.GoogleLegsLeft(); got != 1 {
		t.Fatalf("%d pages to a route, want 1", got)
	}
	r.AddGoogleFares(t.Context(), ringOpts)
	if !r.Success || r.TotalCost != 100+90+120 || r.Error != "" {
		t.Errorf("after Google: %+v", r)
	}
	if want := []string{"HEL->BCN", "BCN->ROM"}; !slices.Equal(d.asked, want) {
		t.Errorf("asked Google for %v, want %v", d.asked, want)
	}
}

// A leg Google itself has no fare for is not asked again.
func TestNoGooglePageForALegGoogleCannotPrice(t *testing.T) {
	d := &googleDesk{kiwi: aRing(), google: map[string]float64{"HEL->BCN": 100}}
	delete(d.kiwi, "BCN->ROM")
	delete(d.kiwi, "ROM->BCN")
	d.install(t)
	r, _ := OptimizeMultiCity(t.Context(), "HEL", []string{"BCN", "ROM"}, ringOpts)
	r.AddGoogleFares(t.Context(), ringOpts) // BCN->ROM
	r.AddGoogleFares(t.Context(), ringOpts) // ROM->BCN
	if left := r.GoogleLegsLeft(); left != 0 || r.Success || !strings.Contains(r.Error, "no complete route") {
		t.Errorf("%d pages left, %+v", left, r)
	}
	if len(d.asked) != 3 {
		t.Errorf("asked Google for %v", d.asked)
	}
}
