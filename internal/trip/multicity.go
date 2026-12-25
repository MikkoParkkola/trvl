package trip

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/MikkoParkkola/trvl/internal/flights"
	"github.com/MikkoParkkola/trvl/internal/models"
)

// MultiCityOptions configures a multi-city trip optimization.
type MultiCityOptions struct {
	DepartDate string // YYYY-MM-DD: the date of every leg but the one home
	ReturnDate string // YYYY-MM-DD: the date of the leg back home (DepartDate when empty)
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
	Error          string   `json:"error,omitempty"`

	legs   *legPrices // the prices behind the route, for AddGoogleFares
	cities []string   // as the user listed them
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
// For each leg, it fetches the cheapest one-way flight price. For N cities,
// there are N! permutations (720 for N=6), each requiring N+1 price lookups.
// To avoid excessive API calls, prices are cached in a map.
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
	if opts.ReturnDate != "" {
		back, err := time.Parse("2006-01-02", opts.ReturnDate)
		if err != nil {
			return nil, fmt.Errorf("return_date %q is not a YYYY-MM-DD date", opts.ReturnDate)
		}
		// Every leg but the one home flies on depart_date, so home cannot be earlier.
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

	client := newCompoundSearchClient()
	// One user action: the leg from home to the first city asks Google its
	// page; the other legs are priced by the other providers (MIK-11488 RT.7).
	action := flights.WithGoogleGrant(ctx)
	// One ranking currency for every leg, resolved once: a fare in any other
	// currency is no price for its leg, so the legs of a route always add up.
	cur := flights.RankingCurrency(flights.SearchOptions{RankingCurrency: opts.Currency})

	// Fetch prices concurrently with bounded parallelism.
	var mu sync.Mutex
	found := newLegPrices()

	sem := make(chan struct{}, 5) // max 5 concurrent API calls
	var wg sync.WaitGroup

	for _, l := range legLookups(homeAirport, cities, opts) {
		wg.Add(1)
		go func(from, to, date string) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()

			legCtx := flights.WithoutGooglePage(action)
			asksGoogle := from == homeAirport && to == cities[0]
			if asksGoogle {
				legCtx = action
			}
			result, err := searchLeg(legCtx, client, from, to, date, flights.SearchOptions{
				SortBy: models.SortCheapest, Adults: 1, RankingCurrency: cur,
			})
			mu.Lock()
			defer mu.Unlock()
			found.record(from+"->"+to, result, err, cur, asksGoogle)
		}(l.from, l.to, l.date)
	}
	wg.Wait()

	result := optimizeRoute(homeAirport, cities, found.price, cur, opts).withLegs(found, cities)
	legs := unpricedLegList(homeAirport, cities, found.price, found.why)
	if !result.Success {
		result.Error = "no complete route: no fare for " + capLegs(legs)
	} else if len(legs) > 0 {
		// Some orders could not be priced: the route is the best among the priced ones.
		result.UnpricedLegs = capLegList(legs)
	}
	return result, nil
}

// legLookup is one leg to price: between two airports, on one date.
type legLookup struct{ from, to, date string }

// legLookups lists every leg between the airports once, each with the date it
// is searched for: a leg back home on the return date when there is one, every
// other leg on the departure date.
func legLookups(home string, cities []string, opts MultiCityOptions) []legLookup {
	codes := append([]string{home}, cities...)
	var out []legLookup
	seen := make(map[string]bool)
	for _, from := range codes {
		for _, to := range codes {
			if from == to || seen[from+"->"+to] {
				continue
			}
			seen[from+"->"+to] = true
			out = append(out, legLookup{from, to, legDate(home, to, opts)})
		}
	}
	return out
}

// legDate is the date a leg to the airport to is searched and priced for.
func legDate(home, to string, opts MultiCityOptions) string {
	if to == home && opts.ReturnDate != "" {
		return opts.ReturnDate
	}
	return opts.DepartDate
}

// optimizeRoute finds the cheapest routing order given pre-fetched prices, all
// in the currency cur.
func optimizeRoute(homeAirport string, cities []string, priceCache map[string]float64, cur string, opts MultiCityOptions) *MultiCityResult {
	bestOrder := make([]string, len(cities))
	bestCost := math.MaxFloat64
	worstCost := 0.0
	permutationCount := 0
	currentOrder := make([]string, 0, len(cities))
	used := make([]bool, len(cities))

	var visit func(last string, cost float64)
	visit = func(last string, cost float64) {
		if len(currentOrder) == len(cities) {
			back := priceCache[last+"->"+homeAirport]
			if back <= 0 {
				return // no fare for the way home: not a route with a price
			}
			total := cost + back
			permutationCount++
			if total < bestCost {
				bestCost = total
				copy(bestOrder, currentOrder)
			}
			if total > worstCost {
				worstCost = total
			}
			return
		}

		for i, city := range cities {
			if used[i] {
				continue
			}
			leg := priceCache[last+"->"+city]
			if leg <= 0 {
				continue // no fare for this leg: no route through it has a price
			}
			used[i] = true
			currentOrder = append(currentOrder, city)
			visit(city, cost+leg)
			currentOrder = currentOrder[:len(currentOrder)-1]
			used[i] = false
		}
	}
	visit(homeAirport, 0)

	if permutationCount == 0 {
		return &MultiCityResult{
			HomeAirport: homeAirport,
			Error:       "no complete route: no fare for " + capLegs(unpricedLegList(homeAirport, cities, priceCache, nil)),
		}
	}

	// Build segments for the best route.
	route := append([]string{homeAirport}, bestOrder...)
	route = append(route, homeAirport)

	// Build segments: every leg is in cur, priced for its own date.
	var segments []Segment
	for i := 0; i < len(route)-1; i++ {
		key := route[i] + "->" + route[i+1]
		segments = append(segments, Segment{
			From:     route[i],
			To:       route[i+1],
			Date:     legDate(homeAirport, route[i+1], opts),
			Price:    priceCache[key],
			Currency: cur,
		})
	}

	return &MultiCityResult{
		Success:      true,
		HomeAirport:  homeAirport,
		OptimalOrder: bestOrder,
		Segments:     segments,
		TotalCost:    bestCost,
		Currency:     cur,
		WorstCost:    worstCost,
		Savings:      worstCost - bestCost,
		Permutations: permutationCount,
	}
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

// unpricedLegList names the legs between the airports that have no fare, in a
// fixed order, each with its reason from why when it has one.
func unpricedLegList(home string, cities []string, priceCache map[string]float64, why map[string]string) []string {
	codes := append([]string{home}, cities...)
	var missing []string
	for _, from := range codes {
		for _, to := range codes {
			if leg := from + "->" + to; from != to && priceCache[leg] <= 0 {
				if why[leg] != "" {
					leg += " (" + why[leg] + ")"
				}
				missing = append(missing, leg)
			}
		}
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

// searchLeg is the one-way search behind each leg; tests swap in a fake.
var searchLeg = flights.SearchFlightsWithClient

// cheapestLegFare is the cheapest priced fare of a leg search in cur, or 0 (no
// fare) with the reason: the search failed, its fares had no exchange rate to
// cur, or it found none. A leg with no fare is left out of every route.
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
