package trip

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"
)

// MIK-11661: every leg of a multi-city trip is priced on the day it is flown.

const (
	// maxExactLookups is every leg of every order of three cities on its own day.
	maxExactLookups = 18
	// ordersOnRealDays is how many orders of a longer trip get their own days.
	ordersOnRealDays = 3
)

// legLookup is one leg to price: between two airports, on one date.
type legLookup struct{ from, to, date string }

func (l legLookup) String() string { return l.from + "->" + l.to }

// tripPlan is a multi-city trip before its order is chosen.
type tripPlan struct {
	home   string
	cities []string       // as the user listed them
	nights map[string]int // by city
	depart time.Time
	days   int  // from the first leg to the leg home
	spread bool // the nights were not given
	ranked bool // the orders were ranked first, and only the best got their own days
}

// newTripPlan reads the nights of a trip. Without them they are spread evenly
// up to the day home; with no return date either (back is depart), every leg
// is flown on the departure date.
func newTripPlan(home string, cities []string, depart, back time.Time, opts MultiCityOptions) (tripPlan, error) {
	p := tripPlan{home: home, cities: cities, nights: make(map[string]int, len(cities)), depart: depart}
	p.days = int(back.Sub(depart).Hours() / 24)
	if len(opts.Nights) == 0 {
		p.spread = true
		for i, c := range cities {
			p.nights[c] = p.days / len(cities)
			if i < p.days%len(cities) {
				p.nights[c]++
			}
		}
		return p, nil
	}
	if len(opts.Nights) != len(cities) {
		return p, fmt.Errorf("nights needs one number for each of the %d cities, in the same order (got %d)", len(cities), len(opts.Nights))
	}
	sum := 0
	for i, n := range opts.Nights {
		if n < 0 {
			return p, fmt.Errorf("nights in %s cannot be %d", cities[i], n)
		}
		p.nights[cities[i]] = n
		sum += n
	}
	if opts.ReturnDate != "" && sum != p.days {
		return p, fmt.Errorf("nights add up to %d, but there are %d nights from %s to %s", sum, p.days, opts.DepartDate, opts.ReturnDate)
	}
	p.days = sum
	return p, nil
}

func (p tripPlan) day(n int) string { return p.depart.AddDate(0, 0, n).Format(time.DateOnly) }

// legs is the trip in one order, each leg on the day it is flown.
func (p tripPlan) legs(order []string) []legLookup {
	legs := make([]legLookup, 0, len(order)+1)
	at, day := p.home, 0
	for _, city := range order {
		legs = append(legs, legLookup{at, city, p.day(day)})
		at, day = city, day+p.nights[city]
	}
	return append(legs, legLookup{at, p.home, p.day(day)})
}

// lookups lists every leg of the orders once.
func (p tripPlan) lookups(orders [][]string) []legLookup {
	var out []legLookup
	seen := make(map[legLookup]bool)
	for _, order := range orders {
		for _, l := range p.legs(order) {
			if !seen[l] {
				seen[l] = true
				out = append(out, l)
			}
		}
	}
	return out
}

// onRankingDay is a leg on the one day its pair of cities is searched for when the
// orders are ranked: out and home on their own days, the rest halfway.
func (p tripPlan) onRankingDay(l legLookup) legLookup {
	if l.from != p.home && l.to != p.home {
		l.date = p.day(p.days / 2)
	}
	return l
}

// rankingLookups is one search per pair of airports.
func (p tripPlan) rankingLookups() []legLookup {
	codes := append([]string{p.home}, p.cities...)
	var out []legLookup
	for _, from := range codes {
		for _, to := range codes {
			if from == to {
				continue
			}
			day := 0
			if to == p.home {
				day = p.days
			}
			out = append(out, p.onRankingDay(legLookup{from, to, p.day(day)}))
		}
	}
	return out
}

// cheapestOrders is the n cheapest orders on the ranking prices.
func (p *legPrices) cheapestOrders(plan tripPlan, orders [][]string, n int) [][]string {
	type priced struct {
		order []string
		total float64
	}
	var all []priced
	for _, order := range orders {
		legs := plan.legs(order)
		for i := range legs {
			legs[i] = plan.onRankingDay(legs[i])
		}
		if total, ok := legsCost(legs, p.price); ok {
			all = append(all, priced{order, total})
		}
	}
	slices.SortStableFunc(all, func(a, b priced) int { return cmp.Compare(a.total, b.total) })
	var best [][]string
	for _, o := range all[:min(n, len(all))] {
		best = append(best, o.order)
	}
	return best
}

// notes tell how the days were chosen, and that not every order was priced on
// its own days.
func (p tripPlan) notes(r *MultiCityResult) []string {
	var notes []string
	if len(p.cities) > 1 && p.spread {
		if p.days == 0 {
			notes = append(notes, fmt.Sprintf("Every flight is priced on %s. Give a return date or the nights per city to price each on its own day.", p.day(0)))
		} else {
			stays := make([]string, len(r.OptimalOrder))
			for i, c := range r.OptimalOrder {
				stays[i] = fmt.Sprintf("%d in %s", p.nights[c], c)
			}
			notes = append(notes, "Nights spread evenly: "+strings.Join(stays, ", ")+". Give the nights per city to change this.")
		}
	}
	all := 1
	for i := range p.cities {
		all *= i + 1
	}
	if p.ranked && r.Permutations < all {
		notes = append(notes, fmt.Sprintf("Best of the orders priced on their real days: %d of %d. The rest were left out on fares for one day per flight, so one of them can still be cheaper.", r.Permutations, all))
	}
	return notes
}
