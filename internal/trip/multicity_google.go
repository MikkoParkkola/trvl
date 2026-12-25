package trip

import (
	"cmp"
	"context"
	"slices"
	"strings"

	"github.com/MikkoParkkola/trvl/internal/flights"
	"github.com/MikkoParkkola/trvl/internal/models"
)

// MIK-11547: an optimised multi-city trip has Google's fare for one leg. In
// the terminal the other legs of the route found are then asked one by one;
// the Google client keeps the pages apart.

// maxExtraGoogleLegs keeps one command at five Google pages, with the one the
// optimisation itself may ask.
const maxExtraGoogleLegs = 4

// legPrices is everything known about the legs of a trip, by "FROM->TO".
type legPrices struct {
	price  map[string]float64
	source map[string]string // the provider whose fare the price is
	why    map[string]string // why a leg has no price
	google map[string]bool   // legs Google answered
	// refused is set when Google was asked for a leg and did not answer it.
	refused bool
}

func newLegPrices() *legPrices {
	return &legPrices{price: map[string]float64{}, source: map[string]string{}, why: map[string]string{}, google: map[string]bool{}}
}

// record keeps what one leg search found. A leg searched before keeps its
// lower price: both were on sale moments apart.
func (p *legPrices) record(leg string, result *models.FlightSearchResult, err error, cur string, askedGoogle bool) {
	if askedGoogle {
		p.google[leg] = googleAnswered(result)
		p.refused = !p.google[leg]
	}
	price, why := cheapestLegFare(result, err, cur)
	if old := p.price[leg]; old > 0 && (price <= 0 || old <= price) {
		return
	}
	p.price[leg], p.why[leg], p.source[leg] = price, why, ""
	if price > 0 {
		for _, f := range result.Flights {
			if f.Price == price && strings.EqualFold(f.Currency, cur) {
				p.source[leg] = cmp.Or(f.Provider, f.CheapestSource)
				break
			}
		}
	}
}

// googleAnswered reports whether Google Flights answered this search, with
// fares or with none.
func googleAnswered(result *models.FlightSearchResult) bool {
	if result == nil {
		return false
	}
	for _, st := range result.ProviderStatuses {
		if st.ID == "google_flights" {
			return st.Status == models.StatusOK || st.Status == models.StatusCheckedHit || st.Status == models.StatusCheckedNoHit
		}
	}
	return false
}

// describe fills in, per segment, whose fare it is, and names the legs of the
// route Google has not answered.
func (p *legPrices) describe(r *MultiCityResult) {
	r.legs, r.GoogleNotAsked = p, nil
	for i, s := range r.Segments {
		leg := s.From + "->" + s.To
		r.Segments[i].Source = p.source[leg]
		if !p.google[leg] {
			r.GoogleNotAsked = append(r.GoogleNotAsked, leg)
		}
	}
}

// GoogleLegsLeft is how many legs AddGoogleFares would ask Google for: none
// when there is no route, or when Google did not answer the last leg asked.
func (r *MultiCityResult) GoogleLegsLeft() int {
	if !r.Success || r.legs == nil || r.legs.refused {
		return 0
	}
	return min(len(r.GoogleNotAsked), maxExtraGoogleLegs)
}

// AddGoogleFares asks Google for the legs of the route it has not answered,
// the dearest first, and updates the prices. A fare can only lower a price on
// the route, which was already the cheapest, so the route stays. It stops at
// the first leg Google does not answer, or when ctx ends; what was found until
// then is kept. Each leg is one Google page, so ctx must carry no grant.
func (r *MultiCityResult) AddGoogleFares(ctx context.Context, opts MultiCityOptions) {
	left := r.GoogleLegsLeft()
	if left == 0 {
		return
	}
	asks := slices.DeleteFunc(slices.Clone(r.Segments), func(s Segment) bool { return r.legs.google[s.From+"->"+s.To] })
	slices.SortStableFunc(asks, func(a, b Segment) int { return cmp.Compare(b.Price, a.Price) })
	client := newCompoundSearchClient()
	for _, s := range asks[:left] {
		result, err := searchLeg(flights.WithGoogleGrant(ctx), client, s.From, s.To, s.Date, flights.SearchOptions{
			SortBy: models.SortCheapest, Adults: 1, RankingCurrency: r.Currency,
		})
		if ctx.Err() != nil {
			break
		}
		r.legs.record(s.From+"->"+s.To, result, err, r.Currency, true)
		if r.legs.refused {
			break
		}
	}
	unpriced := r.UnpricedLegs
	*r = *optimizeRoute(r.HomeAirport, r.cities, r.legs.price, r.Currency, opts).withLegs(r.legs, r.cities)
	r.UnpricedLegs = unpriced
}

// withLegs attaches the leg prices a result was built from.
func (r *MultiCityResult) withLegs(p *legPrices, cities []string) *MultiCityResult {
	r.cities = cities
	p.describe(r)
	return r
}
