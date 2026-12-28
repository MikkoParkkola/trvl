// Package faretruth finds the cheapest trip that a day of recorded fares allows,
// to measure trvl's own search against. It uses no other trvl code on purpose:
// a fault in the search must not be repeated here.
package faretruth

import (
	"math"
	"slices"
	"sort"
	"time"
)

// The rules. A result means nothing without them.
const (
	flexDays     = 3
	airportCents = 2500         // for each end of a direction at another airport than asked
	minChange    = 3 * 60 * 60  // seconds between two tickets
	maxChange    = 12 * 60 * 60 // both limits are allowed
)

// cities are the airports that stand in for each other.
var cities = [][]string{{"EWR", "JFK", "LGA"}, {"OAK", "SFO"}}

// Ticket is one recorded one-way ticket. Dep and Arr are instants in Unix
// seconds: the first departure and the last arrival, 0 when not recorded.
type Ticket struct {
	From, To, Date string
	Dep, Arr       int64
	Cents          int64
	Airline        string
}

// timed says that the ticket may be used where times are compared. One without
// both instants is good only for a one-way trip on its own.
func (t Ticket) timed() bool { return t.Dep != 0 && t.Arr != 0 }

// Question asks for a trip as seen on one search day. Return is empty for one way.
type Question struct{ Search, From, To, Depart, Return string }

// Trip is one or two tickets for each direction.
type Trip struct{ Out, Back []Ticket }

// Scope says which trips count.
type Scope int

// The scopes, each allowing more than the one before.
const (
	ScopeTogether Scope = iota // asked airports, one ticket, both dates moved by the same days
	ScopeDates                 // the same, each date moved on its own
	ScopeAll                   // also nearby airports and two tickets for a direction
)

// Cost is the price of the tickets plus the charge for airports not asked for.
func (t Trip) Cost(q Question) int64 {
	return wayCost(t.Out, q.From, q.To) + wayCost(t.Back, q.To, q.From)
}

func wayCost(way []Ticket, from, to string) int64 {
	if len(way) == 0 {
		return 0
	}
	var sum int64
	for _, t := range way {
		sum += t.Cents
	}
	if way[0].From != from {
		sum += airportCents
	}
	if way[len(way)-1].To != to {
		sum += airportCents
	}
	return sum
}

// Best gives the cheapest trip for a question, and false when there is none.
// It remembers its answers, so a Day is not for use by several goroutines here.
func (d *Day) Best(q Question, s Scope) (Trip, bool) {
	key := asked{q, s}
	if t, ok := d.best[key]; ok {
		return t, len(t.Out) > 0
	}
	t, ok := d.search(q, s)
	d.best[key] = t
	return t, ok
}

type asked struct {
	q Question
	s Scope
}

func (d *Day) search(q Question, s Scope) (Trip, bool) {
	if s != ScopeTogether {
		return d.cheapest(q, s, -flexDays, flexDays, -flexDays, flexDays)
	}
	var best Trip
	found := false
	for shift := -flexDays; shift <= flexDays; shift++ {
		if t, ok := d.cheapest(q, s, shift, shift, shift, shift); ok && (!found || t.Cost(q) < best.Cost(q)) {
			best, found = t, true
		}
	}
	return best, found
}

// Exact gives the cheapest trip on exactly the asked days and airports, one
// ticket for each direction: what a source answers to a plain search.
func (d *Day) Exact(q Question) (Trip, bool) { return d.cheapest(q, ScopeDates, 0, 0, 0, 0) }

func (d *Day) cheapest(q Question, s Scope, outFrom, outTo, backFrom, backTo int) (Trip, bool) {
	outs := d.ways(q.From, q.To, q.Depart, s, outFrom, outTo)
	if q.Return == "" {
		best, cost := -1, int64(math.MaxInt64)
		for i, w := range outs {
			if c := wayCost(w, q.From, q.To); c < cost {
				best, cost = i, c
			}
		}
		if best < 0 {
			return Trip{}, false
		}
		return Trip{Out: outs[best]}, true
	}
	// Both lists in the order of time: for each way home, the cheapest way out
	// that has landed before it leaves.
	landed := func(w []Ticket) int64 { return w[len(w)-1].Arr }
	untimed := func(w []Ticket) bool { return !w[0].timed() }
	outs = slices.DeleteFunc(outs, untimed)
	backs := slices.DeleteFunc(d.ways(q.To, q.From, q.Return, s, backFrom, backTo), untimed)
	sort.SliceStable(outs, func(i, j int) bool { return landed(outs[i]) < landed(outs[j]) })
	sort.SliceStable(backs, func(i, j int) bool { return backs[i][0].Dep < backs[j][0].Dep })
	var best Trip
	found, next, out, outCost := false, 0, -1, int64(math.MaxInt64)
	for _, b := range backs {
		for ; next < len(outs) && landed(outs[next]) < b[0].Dep; next++ {
			if c := wayCost(outs[next], q.From, q.To); c < outCost {
				out, outCost = next, c
			}
		}
		if out < 0 {
			continue
		}
		if t := (Trip{Out: outs[out], Back: b}); !found || t.Cost(q) < best.Cost(q) {
			best, found = t, true
		}
	}
	return best, found
}

// ways lists each way to make one direction within the days first..last.
func (d *Day) ways(from, to, day string, s Scope, first, last int) [][]Ticket {
	start, err := time.Parse(time.DateOnly, day)
	if err != nil {
		return nil
	}
	froms, tos := []string{from}, []string{to}
	if s == ScopeAll {
		froms, tos = city(from), city(to)
	}
	var ways [][]Ticket
	for shift := first; shift <= last; shift++ {
		date := start.AddDate(0, 0, shift).Format(time.DateOnly)
		for _, f := range froms {
			for _, t := range tos {
				for _, k := range d.On(f, t, date) {
					ways = append(ways, []Ticket{k})
				}
				if s == ScopeAll {
					ways = d.appendChanges(ways, f, t, date)
				}
			}
		}
	}
	return ways
}

// appendChanges adds the ways made of two tickets.
func (d *Day) appendChanges(ways [][]Ticket, from, to, date string) [][]Ticket {
	for _, via := range d.places {
		if via == from || via == to {
			continue
		}
		onward := d.leaving(via, to)
		for _, a := range d.On(from, via, date) {
			if !a.timed() {
				continue
			}
			i := sort.Search(len(onward), func(i int) bool { return onward[i].Dep >= a.Arr+minChange })
			for ; i < len(onward) && onward[i].Dep <= a.Arr+maxChange; i++ {
				ways = append(ways, []Ticket{a, onward[i]})
			}
		}
	}
	return ways
}

func city(airport string) []string {
	for _, c := range cities {
		for _, a := range c {
			if a == airport {
				return c
			}
		}
	}
	return []string{airport}
}
