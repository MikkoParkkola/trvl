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
// the terminal the other legs of the route found, or the ones missing to a
// route, are then asked one by one; the Google client keeps the pages apart.

// maxExtraGoogleLegs keeps one command at five Google pages, with the one the
// optimisation itself may ask.
const maxExtraGoogleLegs = 4

// legPrices is everything known about the legs of a trip, by "FROM->TO".
type legPrices struct {
	price  map[string]float64
	source map[string]string // the provider whose fare the price is
	why    map[string]string // why a leg has no price
	google map[string]bool   // legs Google answered
	cur    string            // the currency of every price
	// refused is set when Google was asked for a leg and did not answer it.
	refused bool
}

func newLegPrices(cur string) *legPrices {
	return &legPrices{cur: cur, price: map[string]float64{}, source: map[string]string{}, why: map[string]string{}, google: map[string]bool{}}
}

// record keeps what one leg search found. A leg searched before keeps its
// lower price: both were on sale moments apart.
func (p *legPrices) record(leg string, result *models.FlightSearchResult, err error, cur string, askedGoogle bool) {
	if askedGoogle {
		p.google[leg] = result != nil && models.GoogleAnswered(result.ProviderStatuses)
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
// when Google did not answer the last leg asked, or could not complete a route.
func (r *MultiCityResult) GoogleLegsLeft() int { return len(r.googleAsks()) }

// googleAsks lists the legs worth a Google page, as "FROM->TO". With a route:
// its legs Google has not answered, the dearest first. Without one: the legs
// with no price of the order that lacks the fewest.
func (r *MultiCityResult) googleAsks() []string {
	if r.legs == nil || r.legs.refused {
		return nil
	}
	if !r.Success {
		return r.legsToARoute()
	}
	left := slices.DeleteFunc(slices.Clone(r.Segments), func(s Segment) bool { return r.legs.google[s.From+"->"+s.To] })
	slices.SortStableFunc(left, func(a, b Segment) int { return cmp.Compare(b.Price, a.Price) })
	var asks []string
	for _, s := range left[:min(len(left), maxExtraGoogleLegs)] {
		asks = append(asks, s.From+"->"+s.To)
	}
	return asks
}

// legsToARoute is the shortest list of legs that, once priced, completes a
// route, or nil when Google has no fare for one of them or it is too long.
func (r *MultiCityResult) legsToARoute() []string {
	var best []string
	for _, order := range permutations(r.cities) {
		var missing []string
		hopeless := false
		stops := append(append([]string{r.HomeAirport}, order...), r.HomeAirport)
		for i, from := range stops[:len(stops)-1] {
			if leg := from + "->" + stops[i+1]; r.legs.price[leg] <= 0 {
				missing = append(missing, leg)
				hopeless = hopeless || r.legs.google[leg]
			}
		}
		if !hopeless && len(missing) <= maxExtraGoogleLegs && (best == nil || len(missing) < len(best)) {
			best = missing
		}
	}
	return best
}

// AddGoogleFares asks Google for the legs of googleAsks and updates the
// result. On a route a fare can only lower a price, and the route was already
// the cheapest, so it stays. It stops at the first leg Google does not answer,
// or when ctx ends; what was found until then is kept. Each leg is one Google
// page, so ctx must carry no grant.
func (r *MultiCityResult) AddGoogleFares(ctx context.Context, opts MultiCityOptions) {
	asks := r.googleAsks()
	if len(asks) == 0 {
		return
	}
	cur := r.legs.cur
	for _, leg := range asks {
		from, to, _ := strings.Cut(leg, "->")
		result, err := searchLeg(flights.WithGoogleGrant(ctx), from, to, legDate(r.HomeAirport, to, opts), flights.SearchOptions{
			SortBy: models.SortCheapest, Adults: 1, RankingCurrency: cur,
		})
		if ctx.Err() != nil {
			break
		}
		r.legs.record(leg, result, err, cur, true)
		if r.legs.refused {
			break
		}
	}
	*r = *r.legs.route(r.HomeAirport, r.cities, opts)
}

// route is the best route the leg prices allow, with the legs they lack.
func (p *legPrices) route(home string, cities []string, opts MultiCityOptions) *MultiCityResult {
	result := optimizeRoute(home, cities, p.price, p.cur, opts).withLegs(p, cities)
	legs := unpricedLegList(home, cities, p.price, p.why)
	if !result.Success {
		result.Error = "no complete route: no fare for " + capLegs(legs)
	} else if len(legs) > 0 {
		// Some orders could not be priced: the route is the best among the priced ones.
		result.UnpricedLegs = capLegList(legs)
	}
	return result
}

// withLegs attaches the leg prices a result was built from.
func (r *MultiCityResult) withLegs(p *legPrices, cities []string) *MultiCityResult {
	r.cities = cities
	p.describe(r)
	return r
}
