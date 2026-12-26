package trip

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/MikkoParkkola/trvl/internal/flights"
	"github.com/MikkoParkkola/trvl/internal/models"
)

// MultiCityOptions configures a multi-city trip optimization.
type MultiCityOptions struct {
	DepartDate string // YYYY-MM-DD: the date of the first leg
	ReturnDate string // YYYY-MM-DD: the date of the leg back home (empty: after Nights, or DepartDate)
	Nights     []int  // nights in each city, as listed (empty: spread evenly up to ReturnDate)
	Currency   string // every leg is searched and priced in it (empty: display currency preference, else EUR)
}

// Segment represents a flight between two cities, priced for Date.
type Segment struct {
	From     string  `json:"from"`
	To       string  `json:"to"`
	Date     string  `json:"date"`
	Price    float64 `json:"price"`
	Currency string  `json:"currency"`
	Source   string  `json:"source,omitempty"` // the provider whose fare Price is
}

// MultiCityResult is the top-level response for a multi-city optimization.
type MultiCityResult struct {
	Success      bool      `json:"success"`
	HomeAirport  string    `json:"home_airport"`
	OptimalOrder []string  `json:"optimal_order"`
	Segments     []Segment `json:"segments"`
	TotalCost    float64   `json:"total_cost"`
	Currency     string    `json:"currency"`
	WorstCost    float64   `json:"worst_cost"`
	Savings      float64   `json:"savings"`
	Permutations int       `json:"permutations_checked"`
	// UnpricedLegs names the legs with no price, and why, when the route found
	// is only the best among the priced orders.
	UnpricedLegs []string `json:"unpriced_legs,omitempty"`
	// GoogleNotAsked names the legs of the route without an answer from Google
	// Flights: one search asks it for one leg.
	GoogleNotAsked []string `json:"google_not_asked,omitempty"`
	// Notes say how the days were chosen and how many orders were priced on them.
	Notes []string `json:"notes,omitempty"`
	Error string   `json:"error,omitempty"`

	legs   *legPrices // the prices behind the route, for AddGoogleFares
	plan   tripPlan
	orders [][]string // the orders priced on their own days
}

// MarshalJSON writes a failed result without cost fields: no route was priced,
// so a zero there would read as a free trip. A priced result is written whole,
// a zero saving included.
func (r MultiCityResult) MarshalJSON() ([]byte, error) {
	type plain MultiCityResult
	if r.Success {
		return json.Marshal(plain(r))
	}
	return json.Marshal(struct {
		Success     bool   `json:"success"`
		HomeAirport string `json:"home_airport"`
		Error       string `json:"error,omitempty"`
	}{r.Success, r.HomeAirport, r.Error})
}

// OptimizeMultiCity finds the cheapest routing order for visiting multiple cities.
//
// Given a home airport and a list of cities to visit (max 6), it tries all
// permutations of visit order and returns the one with the lowest total flight
// cost. The route is: home -> city1 -> city2 -> ... -> cityN -> home.
//
// Each leg is priced on the day it is flown: a leg leaves a city after the
// nights spent there. Up to three cities that is at most 18 searches. With
// more, the orders are ranked on one search per pair of cities, and only the
// best few are priced on their own days.
func OptimizeMultiCity(ctx context.Context, homeAirport string, cities []string, opts MultiCityOptions) (*MultiCityResult, error) {
	if homeAirport == "" {
		return nil, fmt.Errorf("home airport is required")
	}
	if len(cities) == 0 {
		return nil, fmt.Errorf("at least one city is required")
	}
	if len(cities) > 6 {
		return nil, fmt.Errorf("maximum 6 cities supported (got %d); N! permutations grow too fast", len(cities))
	}
	if opts.DepartDate == "" {
		return nil, fmt.Errorf("depart_date is required")
	}
	depart, err := time.Parse("2006-01-02", opts.DepartDate)
	if err != nil {
		return nil, fmt.Errorf("depart_date %q is not a YYYY-MM-DD date", opts.DepartDate)
	}
	back := depart
	if opts.ReturnDate != "" {
		back, err = time.Parse("2006-01-02", opts.ReturnDate)
		if err != nil {
			return nil, fmt.Errorf("return_date %q is not a YYYY-MM-DD date", opts.ReturnDate)
		}
		if back.Before(depart) {
			return nil, fmt.Errorf("return_date %s is before depart_date %s", opts.ReturnDate, opts.DepartDate)
		}
	}
	listed := make(map[string]bool, len(cities))
	for _, c := range cities {
		if strings.EqualFold(c, homeAirport) {
			return nil, fmt.Errorf("%s is the home airport: leave it out of the cities to visit", strings.ToUpper(homeAirport))
		}
		if up := strings.ToUpper(c); listed[up] {
			return nil, fmt.Errorf("%s is listed twice in the cities to visit", up)
		} else {
			listed[up] = true
		}
	}

	plan, err := newTripPlan(homeAirport, cities, depart, back, opts)
	if err != nil {
		return nil, err
	}

	// One user action: the leg from home to the first city asks Google its
	// page; the other legs are priced by the other providers (MIK-11488 RT.7).
	action := flights.WithGoogleGrant(ctx)
	// One ranking currency for every leg, resolved once: a fare in any other
	// currency is no price for its leg, so the legs of a route always add up.
	cur := flights.RankingCurrency(flights.SearchOptions{RankingCurrency: opts.Currency})

	found := newLegPrices(cur)
	orders := permutations(cities)
	exact, ranking := plan.lookups(orders), plan.rankingLookups()
	if len(exact) <= max(maxExactLookups, len(ranking)) {
		found.search(action, exact, plan)
		return found.route(plan, orders), nil
	}
	plan.ranked = true
	found.search(action, ranking, plan)
	if best := found.cheapestOrders(plan, orders, ordersOnRealDays); len(best) > 0 {
		orders = best
		found.search(action, plan.lookups(orders), plan)
	}
	return found.route(plan, orders), nil
}

// search prices the legs not asked for yet, five at a time.
func (p *legPrices) search(action context.Context, lookups []legLookup, plan tripPlan) {
	var mu sync.Mutex
	sem := make(chan struct{}, 5) // max 5 concurrent API calls
	var wg sync.WaitGroup
	for _, l := range lookups {
		if slices.Contains(p.asked, l) {
			continue
		}
		p.asked = append(p.asked, l)
		wg.Add(1)
		go func() {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()

			legCtx := flights.WithoutGooglePage(action)
			asksGoogle := l.from == plan.home && l.to == plan.cities[0]
			if asksGoogle {
				legCtx = action
			}
			result, err := searchLeg(legCtx, l.from, l.to, l.date, flights.SearchOptions{
				SortBy: models.SortCheapest, Adults: 1, RankingCurrency: p.cur,
			})
			mu.Lock()
			defer mu.Unlock()
			p.record(l, result, err, p.cur, asksGoogle)
		}()
	}
	wg.Wait()
}

// legsCost is the price of a route, and false when a leg has no fare: a route
// through it has no price.
func legsCost(legs []legLookup, prices map[legLookup]float64) (float64, bool) {
	total := 0.0
	for _, l := range legs {
		if prices[l] <= 0 {
			return 0, false
		}
		total += prices[l]
	}
	return total, true
}

// optimizeRoute finds the cheapest of the orders given pre-fetched prices, all
// in the currency cur.
func optimizeRoute(plan tripPlan, orders [][]string, prices map[legLookup]float64, cur string) *MultiCityResult {
	r := &MultiCityResult{HomeAirport: plan.home}
	for _, order := range orders {
		total, ok := legsCost(plan.legs(order), prices)
		if !ok {
			continue
		}
		r.Permutations++
		if !r.Success || total < r.TotalCost {
			r.Success, r.TotalCost, r.OptimalOrder = true, total, order
		}
		r.WorstCost = max(r.WorstCost, total)
	}
	if !r.Success {
		return r
	}
	r.Currency, r.Savings = cur, r.WorstCost-r.TotalCost
	for _, l := range plan.legs(r.OptimalOrder) {
		r.Segments = append(r.Segments, Segment{From: l.from, To: l.to, Date: l.date, Price: prices[l], Currency: cur})
	}
	return r
}

// routeCost calculates the total cost of a route: home -> perm[0] -> ... -> perm[N-1] -> home.
func routeCost(home string, perm []string, prices map[string]float64) float64 {
	total := 0.0
	route := append([]string{home}, perm...)
	route = append(route, home)

	for i := 0; i < len(route)-1; i++ {
		key := route[i] + "->" + route[i+1]
		total += prices[key]
	}
	return total
}

// unpriced names the legs asked for that have no fare, each with its reason,
// and with its day when the leg can be flown on several.
func (p *legPrices) unpriced(plan tripPlan) []string {
	var missing []string
	for _, l := range p.asked {
		if p.price[l] > 0 {
			continue
		}
		name := l.String()
		if plan.days > 0 && l.from != plan.home && l.to != plan.home {
			name += " on " + l.date
		}
		if p.why[l] != "" {
			name += " (" + p.why[l] + ")"
		}
		missing = append(missing, name)
	}
	return missing
}

// capLegs joins leg names, at most six.
func capLegs(missing []string) string {
	return strings.Join(capLegList(missing), ", ")
}

// capLegList keeps at most six leg names and counts the rest in a last entry.
func capLegList(missing []string) []string {
	if len(missing) > 6 {
		return append(missing[:6:6], fmt.Sprintf("and %d more", len(missing)-6))
	}
	return missing
}

// searchLeg is the flight search behind the trip commands; tests swap in a
// fake. It takes no client: only the shared one asks every flight source.
var searchLeg = flights.SearchFlights

// cheapestLegFare is the cheapest priced fare of a leg search in cur, or 0 (no
// fare) with the reason: the search failed, its fares had no exchange rate to
// cur, a source did not answer, or it found none. A leg with no fare is left
// out of every route.
func cheapestLegFare(result *models.FlightSearchResult, err error, cur string) (float64, string) {
	if err != nil || result == nil || !result.Success {
		return 0, "search failed"
	}
	var inCur []models.FlightResult
	for _, f := range result.Flights {
		if strings.EqualFold(f.Currency, cur) {
			inCur = append(inCur, f)
		}
	}
	if i := models.CheapestPriced(inCur); i >= 0 {
		return inCur[i].Price, ""
	}
	// Priced fares outside cur: in a named currency there was no rate to cur;
	// with no currency at all there is nothing to convert.
	named, unnamed := false, false
	for _, f := range append(append([]models.FlightResult(nil), result.Flights...), result.UnrankedFares...) {
		if f.Price > 0 {
			named, unnamed = named || f.Currency != "", unnamed || f.Currency == ""
		}
	}
	switch {
	case named:
		return 0, "not comparable: no exchange rate to " + cur
	case unnamed:
		return 0, "not comparable: no currency"
	}
	for _, s := range result.ProviderStatuses {
		switch s.Status {
		case models.StatusFailed, models.StatusTimeout, models.StatusRateLimited, models.StatusError:
			return 0, "not every source answered"
		}
	}
	return 0, "no fare found"
}

// permutations generates all permutations of a string slice.
func permutations(input []string) [][]string {
	if len(input) <= 1 {
		return [][]string{append([]string{}, input...)}
	}

	var result [][]string
	for i, elem := range input {
		rest := make([]string, 0, len(input)-1)
		rest = append(rest, input[:i]...)
		rest = append(rest, input[i+1:]...)

		subPerms := permutations(rest)
		for _, sp := range subPerms {
			perm := append([]string{elem}, sp...)
			result = append(result, perm)
		}
	}
	return result
}

// SortSegmentsByPrice sorts segments by price for display.
func SortSegmentsByPrice(segments []Segment) {
	sort.Slice(segments, func(i, j int) bool {
		return segments[i].Price < segments[j].Price
	})
}
