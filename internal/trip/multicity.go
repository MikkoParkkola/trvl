package trip

import (
	"context"
	"fmt"
	"math"
	"sort"
	"strings"
	"sync"

	"github.com/MikkoParkkola/trvl/internal/batchexec"
	"github.com/MikkoParkkola/trvl/internal/flights"
	"github.com/MikkoParkkola/trvl/internal/models"
)

// MultiCityOptions configures a multi-city trip optimization.
type MultiCityOptions struct {
	DepartDate string // YYYY-MM-DD start date
	ReturnDate string // YYYY-MM-DD end date (return to home)
}

// Segment represents a flight between two cities.
type Segment struct {
	From     string  `json:"from"`
	To       string  `json:"to"`
	Price    float64 `json:"price"`
	Currency string  `json:"currency"`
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
	Error        string    `json:"error,omitempty"`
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

	client := newCompoundSearchClient()

	// Build unique lookup pairs.
	allCodes := append([]string{homeAirport}, cities...)
	type priceLookup struct{ from, to string }
	var lookups []priceLookup
	seen := make(map[string]bool)
	for _, from := range allCodes {
		for _, to := range allCodes {
			if from == to {
				continue
			}
			key := from + "->" + to
			if seen[key] {
				continue
			}
			seen[key] = true
			lookups = append(lookups, priceLookup{from, to})
		}
	}

	// Fetch prices concurrently with bounded parallelism.
	var mu sync.Mutex
	priceCache := make(map[string]float64)
	currencyCache := make(map[string]string)

	sem := make(chan struct{}, 5) // max 5 concurrent API calls
	var wg sync.WaitGroup

	for _, l := range lookups {
		wg.Add(1)
		go func(from, to string) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()

			pc := fetchCheapestPriceWithClient(ctx, client, from, to, opts.DepartDate)

			mu.Lock()
			priceCache[from+"->"+to] = pc.price
			if pc.currency != "" {
				currencyCache[from+"->"+to] = pc.currency
			}
			mu.Unlock()
		}(l.from, l.to)
	}
	wg.Wait()

	return optimizeRoute(homeAirport, cities, priceCache, currencyCache), nil
}

// optimizeRoute finds the cheapest routing order given pre-fetched prices.
func optimizeRoute(homeAirport string, cities []string, priceCache map[string]float64, currencyCache map[string]string) *MultiCityResult {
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
			Error:       "no complete route: no fare for " + unpricedLegs(homeAirport, cities, priceCache),
		}
	}

	// Build segments for the best route.
	route := append([]string{homeAirport}, bestOrder...)
	route = append(route, homeAirport)

	// Build segments — use the actual currency from each flight search.
	var segments []Segment
	detectedCurrency := ""
	for i := 0; i < len(route)-1; i++ {
		key := route[i] + "->" + route[i+1]
		cur := currencyCache[key]
		if cur != "" && detectedCurrency == "" {
			detectedCurrency = cur
		}
		segments = append(segments, Segment{
			From:     route[i],
			To:       route[i+1],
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
		Currency:     detectedCurrency,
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

// priceAndCurrency holds a price with its source currency.
type priceAndCurrency struct {
	price    float64
	currency string
}

// unpricedLegs names the legs between the airports that have no fare, at most
// six, in a fixed order.
func unpricedLegs(home string, cities []string, priceCache map[string]float64) string {
	codes := append([]string{home}, cities...)
	var missing []string
	for _, from := range codes {
		for _, to := range codes {
			if from != to && priceCache[from+"->"+to] <= 0 {
				missing = append(missing, from+"->"+to)
			}
		}
	}
	if len(missing) > 6 {
		return strings.Join(missing[:6], ", ") + fmt.Sprintf(" and %d more", len(missing)-6)
	}
	return strings.Join(missing, ", ")
}

// searchLeg is the one-way search behind each leg; tests swap in a fake.
var searchLeg = flights.SearchFlightsWithClient

// fetchCheapestPriceWithClient searches for the cheapest one-way flight
// between two airports. Returns price=0 (no fare) if the search fails or finds
// no ranked fare: the leg is then left out of every route, never priced.
func fetchCheapestPriceWithClient(ctx context.Context, client *batchexec.Client, from, to, date string) priceAndCurrency {
	result, err := searchLeg(ctx, client, from, to, date, flights.SearchOptions{
		SortBy: models.SortCheapest,
		Adults: 1,
	})
	if err != nil || !result.Success || len(result.Flights) == 0 {
		return priceAndCurrency{}
	}

	cheapest := result.Flights[0]
	for _, f := range result.Flights[1:] {
		if f.Price > 0 && f.Price < cheapest.Price {
			cheapest = f
		}
	}
	if cheapest.Price <= 0 {
		return priceAndCurrency{}
	}
	return priceAndCurrency{price: cheapest.Price, currency: cheapest.Currency}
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
