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

// legPrices is everything known about the legs of a trip.
type legPrices struct {
	price  map[legLookup]float64
	source map[legLookup]string // the provider whose fare the price is
	why    map[legLookup]string // why a leg has no price
	google map[legLookup]bool   // legs Google answered
	asked  []legLookup          // every leg searched, in order
	cur    string               // the currency of every price
	// refused is set when Google was asked for a leg and did not answer it.
	refused bool
}

func newLegPrices(cur string) *legPrices {
	return &legPrices{cur: cur, price: map[legLookup]float64{}, source: map[legLookup]string{}, why: map[legLookup]string{}, google: map[legLookup]bool{}}
}

// record keeps what one leg search found. A leg searched before keeps its
// lower price: both were on sale moments apart.
func (p *legPrices) record(leg legLookup, result *models.FlightSearchResult, err error, cur string, askedGoogle bool) {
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
		leg := s.lookup()
		r.Segments[i].Source = p.source[leg]
		if !p.google[leg] {
			r.GoogleNotAsked = append(r.GoogleNotAsked, leg.String())
		}
	}
}

// GoogleLegsLeft is how many legs AddGoogleFares would ask Google for: none
// when Google did not answer the last leg asked, or could not complete a route.
func (r *MultiCityResult) GoogleLegsLeft() int { return len(r.googleAsks()) }

func (s Segment) lookup() legLookup { return legLookup{s.From, s.To, s.Date} }

// googleAsks lists the legs worth a Google page. With a route:
// its legs Google has not answered, the dearest first. Without one: the legs
// with no price of the order that lacks the fewest.
func (r *MultiCityResult) googleAsks() []legLookup {
	if r.legs == nil || r.legs.refused {
		return nil
	}
	if !r.Success {
		return r.legsToARoute()
	}
	left := slices.DeleteFunc(slices.Clone(r.Segments), func(s Segment) bool { return r.legs.google[s.lookup()] })
	slices.SortStableFunc(left, func(a, b Segment) int { return cmp.Compare(b.Price, a.Price) })
	var asks []legLookup
	for _, s := range left[:min(len(left), maxExtraGoogleLegs)] {
		asks = append(asks, s.lookup())
	}
	return asks
}

// legsToARoute is the shortest list of legs that, once priced, completes a
// route, or nil when Google has no fare for one of them or it is too long.
func (r *MultiCityResult) legsToARoute() []legLookup {
	var best []legLookup
	for _, order := range r.orders {
		var missing []legLookup
		hopeless := false
		for _, leg := range r.plan.legs(order) {
			if r.legs.price[leg] <= 0 {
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
func (r *MultiCityResult) AddGoogleFares(ctx context.Context) {
	asks := r.googleAsks()
	if len(asks) == 0 {
		return
	}
	cur := r.legs.cur
	for _, leg := range asks {
		result, err := searchLeg(flights.WithGoogleGrant(ctx), leg.from, leg.to, leg.date, flights.SearchOptions{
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
	*r = *r.legs.route(r.plan, r.orders)
}

// route is the cheapest of the orders the leg prices allow, with the legs they
// lack.
func (p *legPrices) route(plan tripPlan, orders [][]string) *MultiCityResult {
	result := optimizeRoute(plan, orders, p.price, p.cur)
	result.plan, result.orders = plan, orders
	p.describe(result)
	legs := p.unpriced(plan)
	if !result.Success {
		result.Error = "no complete route: no fare for " + capLegs(legs)
		return result
	}
	result.Notes = plan.notes(result, len(orders))
	if len(legs) > 0 {
		// Some orders could not be priced: the route is the best among the priced ones.
		result.UnpricedLegs = capLegList(legs)
	}
	return result
}
