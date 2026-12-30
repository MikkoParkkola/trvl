package main

import (
	"cmp"
	"maps"
	"math"
	"math/rand/v2"
	"slices"
)

type traveller int

const (
	smallBag traveller = iota
	cabinBag
	checkedBag
)

// fees holds the 2022 bag fees, one way: checked at booking, checked at the
// airport, cabin at booking, cabin at the airport. docs/joined-flights.md names the sources.
var fees = map[string][4]float64{
	"AA": {30, 30, 0, 0}, "DL": {30, 30, 0, 0}, "AS": {30, 30, 0, 0}, "HA": {30, 30, 0, 0},
	"UA": {30, 35, 0, 0}, "B6": {30, 35, 0, 0}, "WN": {0, 0, 0, 0},
	"NK": {37, 70, 43, 71}, "F9": {55, 79, 62, 79}, "SY": {30, 50, 30, 50},
}

type setting struct {
	who       traveller
	atAirport bool // bags paid at the airport instead of at booking
	hard      bool // dearer repairs, no free seats, unknown flights count as gone
	priced    bool // the second rule: choose by expected cost
}

const (
	threeHours = 180
	oneHour    = 60
	night      = 150.0
)

// noCabin: the cheapest fares of United and JetBlue take no cabin bag, so it goes in the hold.
func (s setting) noCabin(f *fare) bool {
	return s.who == cabinBag && f.basic && (f.legs[0].airline == "UA" || f.legs[0].airline == "B6")
}

func (s setting) checks(f *fare) bool { return s.who == checkedBag || s.noCabin(f) }

// bag is what the traveller pays for a bag on this ticket.
func (s setting) bag(f *fare) float64 {
	fee, column := fees[f.legs[0].airline], 0
	if s.atAirport {
		column = 1
	}
	switch {
	case s.who == smallBag:
		return 0
	case s.noCabin(f) && s.atAirport: // stopped at the gate
		return map[string]float64{"UA": 60, "B6": 65}[f.legs[0].airline]
	case s.checks(f):
		return fee[column]
	}
	return fee[2+column]
}

func (s setting) paid(f *fare) float64 { return f.price + s.bag(f) }

// changing is the time a self-made change takes: longer if a bag must be collected or handed in.
func (s setting) changing(f, g *fare) int {
	if s.checks(f) || s.checks(g) {
		return 90
	}
	return 45
}

// flown says how a ticketed flight really went. Times are minutes since 1970, UTC.
type flown struct {
	gone      bool
	plan, dep int
	arr       int
}

func (d *data) fly(l leg, s setting) flown {
	local, day := (l.dep+l.zoneFrom)%1440, l.localDay()
	today := d.flights[route{l.airline, l.from, l.to, day}]
	as := func(f flight) flown {
		plan := l.dep + f.dep - local
		return flown{plan: plan, dep: plan + f.depLate, arr: plan + f.minutes + f.arrLate}
	}
	best := -1
	for i, f := range today {
		if gap := abs(f.dep - local); gap <= 15 && (best < 0 || gap < abs(today[best].dep-local)) {
			best = i
		}
	}
	if best >= 0 {
		if !today[best].cancelled {
			return as(today[best])
		}
		for _, f := range today[best+1:] {
			if !f.cancelled && !s.hard {
				return as(f)
			}
		}
		return flown{gone: true}
	}
	for i, f := range today {
		if !f.cancelled && (best < 0 || abs(f.dep-local) < abs(today[best].dep-local)) {
			best = i
		}
	}
	if best >= 0 {
		return as(today[best])
	}
	known := len(today) > 0
	for other := day - 7; other <= day+7; other++ {
		known = known || len(d.flights[route{l.airline, l.from, l.to, other}]) > 0
	}
	if known || s.hard {
		return flown{gone: true}
	}
	return flown{plan: l.dep, dep: l.dep, arr: l.arr}
}

func abs(x int) int { return max(x, -x) }

// late holds the late tickets as one traveller sees them.
type late struct {
	d       *data
	s       setting
	medians map[pair]float64
	overall float64
}

func (d *data) lateTickets(s setting) *late {
	m := &late{d: d, s: s, medians: map[pair]float64{}}
	days := map[pair][]float64{}
	var all []float64
	for k, fares := range d.late {
		cheapest := math.Inf(1)
		for i := range fares {
			cheapest = min(cheapest, s.paid(&fares[i]))
		}
		days[k.pair], all = append(days[k.pair], cheapest), append(all, cheapest)
	}
	for p, prices := range days {
		m.medians[p] = middle(prices)
	}
	if len(all) > 0 {
		m.overall = middle(all)
	}
	return m
}

func (m *late) dearer(price float64) float64 {
	if m.s.hard {
		return 2 * price
	}
	return price
}

// ticket finds the cheapest late ticket from an airport to a searched one on a
// day, leaving at or after ready. With landing set it must reach that airport by a time.
func (m *late) ticket(p pair, day, ready int, landing string, by int) (float64, *fare) {
	best, found := math.Inf(1), (*fare)(nil)
	fares := m.d.late[caseKey{p, 0, day}]
	for i := range fares {
		f := &fares[i]
		last := f.legs[len(f.legs)-1]
		if f.legs[0].dep < ready || landing != "" && (last.to != landing || last.arr > by) {
			continue
		}
		if c := m.s.paid(f); c < best {
			best, found = c, f
		}
	}
	return m.dearer(best), found
}

// repair is the price of getting from where flight lost would have left to the
// end of the trip. start is where the trip began: its price stands in for a
// place without late fares on record.
func (m *late) repair(lost leg, start, to string, ready int) float64 {
	p, day := pair{lost.from, to}, lost.localDay()
	if c, f := m.ticket(p, day, ready, "", 0); f != nil {
		return c
	}
	if c, f := m.ticket(p, day+1, ready, "", 0); f != nil {
		return c + night
	}
	for _, q := range []pair{p, {start, to}} {
		if c, ok := m.medians[q]; ok {
			return m.dearer(c)
		}
	}
	return m.dearer(m.overall)
}

// single is the full cost of one ticket after what really happened.
func (m *late) single(f *fare) float64 {
	cost, ready := m.s.paid(f), 0
	for i, l := range f.legs {
		went := m.d.fly(l, m.s)
		if went.gone {
			back := cost * float64(len(f.legs)-i) / float64(len(f.legs))
			return cost - back + m.repair(l, f.legs[0].from, f.b, max(ready, l.dep+oneHour))
		}
		ready = went.arr + m.s.changing(f, f) // a late flight costs nothing: the airline rebooks the rest
	}
	return cost
}

// joined is the full cost of two tickets after what really happened.
func (m *late) joined(f, g *fare) float64 {
	first, second, change := f.legs[0], g.legs[0], m.s.changing(f, g)
	next := m.d.fly(second, m.s)
	went := m.d.fly(first, m.s)
	if !went.gone {
		return m.s.paid(f) + m.onward(g, first.from, went.arr+change, next)
	}
	ready := first.dep + oneHour
	whole := m.repair(first, first.from, g.b, ready)
	c, reach := m.ticket(pair{first.from, f.b}, first.localDay(), ready, second.from, second.dep-change)
	if reach != nil && c < whole { // a new first ticket still reaches the second flight
		return c + m.onward(g, first.from, reach.legs[len(reach.legs)-1].arr+change, next)
	}
	if next.gone {
		return whole // both tickets are paid back
	}
	return whole + m.s.paid(g)
}

// onward is the cost of the second ticket, or of what replaces it, for a traveller ready at a time.
func (m *late) onward(g *fare, start string, ready int, next flown) float64 {
	second := g.legs[0]
	if next.gone {
		return m.repair(second, start, g.b, max(ready, second.dep+oneHour))
	}
	desk := next.dep
	if m.s.checks(g) {
		desk = min(desk, next.plan) // the bag desk does not wait for a late flight
	}
	if ready > desk {
		return m.s.paid(g) + m.repair(second, start, g.b, ready)
	}
	return m.s.paid(g)
}

// chances is what the second rule knew on the booking day.
type chances struct {
	d      *data
	booked int
	prices map[pair]float64
}

func (c *chances) gone(airline string) float64 {
	n := c.d.cancelled[airline]
	if n[1] < 200 {
		n = [2]int{}
		for _, m := range c.d.cancelled {
			n[0], n[1] = n[0]+m[0], n[1]+m[1]
		}
	}
	return float64(n[0]) / float64(max(n[1], 1))
}

func (c *chances) lateBy(l leg, minutes int) float64 {
	var seen []int
	for _, k := range []delayKey{{l.airline, (l.dep + l.zoneFrom) % 1440 / 180}, {l.airline, -1}, {"", -1}} {
		if seen = c.d.delays[k]; len(seen) >= 200 {
			break
		}
	}
	if len(seen) == 0 {
		return 0
	}
	upTo, _ := slices.BinarySearch(seen, minutes+1)
	return float64(len(seen)-upTo) / float64(len(seen))
}

// price guesses a late ticket from late fares already seen on the booking day.
func (c *chances) price(p pair, paid float64) float64 {
	m, ok := c.prices[p]
	if !ok {
		all := c.d.latePrice[p]
		n, _ := slices.BinarySearchFunc(all, c.booked, func(a datedPrice, day int) int { return cmp.Compare(a.day, day+1) })
		if n > 0 {
			var seen []float64
			for _, a := range all[:n] {
				seen = append(seen, a.price)
			}
			m = middle(seen)
		}
		c.prices[p] = m
	}
	if m == 0 {
		return 2 * paid
	}
	return m
}

func (c *chances) single(f *fare, s setting) float64 {
	paid := s.paid(f)
	risk := 0.0
	for i, l := range f.legs {
		back := paid * float64(len(f.legs)-i) / float64(len(f.legs))
		risk += c.gone(l.airline) * max(0, c.price(pair{l.from, f.b}, paid)-back)
	}
	return paid + risk
}

func (c *chances) joined(f, g *fare, s setting) float64 {
	pf, pg := s.paid(f), s.paid(g)
	one, two := c.gone(f.legs[0].airline), c.gone(g.legs[0].airline)
	late := c.lateBy(f.legs[0], g.legs[0].dep-f.legs[0].arr-s.changing(f, g))
	onward := c.price(pair{g.legs[0].from, g.b}, pg)
	return pf + pg + one*max(0, c.price(pair{f.legs[0].from, g.b}, pf+pg)-pf) + two*max(0, onward-pg) + (1-one)*(1-two)*late*onward
}

// outcome is one case: the best single ticket and what the rule picked.
type outcome struct {
	key            caseKey
	week           int
	single, pick   float64 // full costs
	paid, pickPaid float64 // fare and bags only
	expected       float64 // what the rule compared
	offered        bool
	nonstop        bool // the best single ticket flies direct
	airlines       string
	extra          int // minutes longer than the single ticket
}

// score settles every case for one setting.
func (d *data) score(s setting) []outcome {
	// Every nonstop fare by case, so that pairs are quick to find.
	nonstop := map[caseKey][]*fare{}
	cities := map[string]bool{}
	for k, fares := range d.fares {
		cities[k.from], cities[k.to] = true, true
		for i := range fares {
			if len(fares[i].legs) == 1 {
				nonstop[k] = append(nonstop[k], &fares[i])
			}
		}
	}
	hubs := slices.Sorted(maps.Keys(cities)) // a fixed order, so that equal prices always give the same trip
	tickets := d.lateTickets(s)
	known := map[int]*chances{}
	from, to := dayOf("2022-06-01"), dayOf("2022-09-07")
	var out []outcome
	for k, fares := range d.fares {
		if k.day < from || k.day > to {
			continue
		}
		c := known[k.search]
		if c == nil {
			c = &chances{d, k.search, map[pair]float64{}}
			known[k.search] = c
		}
		worth := func(f *fare) float64 { return s.paid(f) }
		if s.priced {
			worth = func(f *fare) float64 { return c.single(f, s) }
		}
		best, bound := &fares[0], worth(&fares[0])
		for i := range fares[1:] {
			if w := worth(&fares[i+1]); w < bound {
				best, bound = &fares[i+1], w
			}
		}
		var f, g *fare
		for _, hub := range hubs {
			ones := nonstop[caseKey{pair{k.from, hub}, k.search, k.day}]
			twos := nonstop[caseKey{pair{hub, k.to}, k.search, k.day}]
			for _, one := range ones {
				for _, two := range twos {
					wait := two.legs[0].dep - one.legs[0].arr
					least := threeHours
					if s.priced {
						least = oneHour
					}
					if one.legs[0].to != two.legs[0].from || wait < least || wait > 720 {
						continue
					}
					w := s.paid(one) + s.paid(two)
					if w >= bound {
						continue
					}
					if s.priced {
						if w = c.joined(one, two, s); w >= bound {
							continue
						}
					}
					f, g, bound = one, two, w
				}
			}
		}
		o := outcome{key: k, week: (k.day + 3) / 7, single: tickets.single(best), paid: s.paid(best), nonstop: len(best.legs) == 1, expected: bound}
		o.pick, o.pickPaid = o.single, o.paid
		if f != nil {
			o.offered, o.pick, o.pickPaid = true, tickets.joined(f, g), s.paid(f)+s.paid(g)
			o.airlines = f.legs[0].airline + "+" + g.legs[0].airline
			o.extra = g.legs[0].arr - f.legs[0].dep - (best.legs[len(best.legs)-1].arr - best.legs[0].dep)
		}
		out = append(out, o)
	}
	return out
}

// against sets the costs of one rule beside those of the plain rule, case by
// case, so that summarise gives the gain over the plain rule and its range.
func against(plain, other []outcome) []outcome {
	cost := make(map[caseKey]float64, len(plain))
	for _, o := range plain {
		cost[o.key] = o.pick
	}
	out := slices.Clone(other)
	for i := range out {
		out[i].single = cost[out[i].key]
	}
	return out
}

type summary struct {
	saving, low, high float64
	weeks             []float64 // saving week by week
	without           []float64 // saving with each week left out
}

func summarise(all []outcome) summary {
	byWeek := map[int][2]float64{}
	for _, o := range all {
		w := byWeek[o.week]
		byWeek[o.week] = [2]float64{w[0] + o.single, w[1] + o.pick}
	}
	var weeks []int
	total := [2]float64{}
	for w, v := range byWeek {
		weeks = append(weeks, w)
		total[0], total[1] = total[0]+v[0], total[1]+v[1]
	}
	slices.Sort(weeks)
	share := func(v [2]float64) float64 {
		if v[0] == 0 {
			return 0
		}
		return 1 - v[1]/v[0]
	}
	s := summary{saving: share(total)}
	for _, w := range weeks {
		v := byWeek[w]
		s.weeks = append(s.weeks, share(v))
		s.without = append(s.without, share([2]float64{total[0] - v[0], total[1] - v[1]}))
	}
	draw := rand.New(rand.NewPCG(11743, 0)) // #nosec G404 -- anyone must be able to repeat the same range.
	var again []float64
	for range 2000 {
		var t [2]float64
		for range weeks {
			v := byWeek[weeks[draw.IntN(len(weeks))]]
			t[0], t[1] = t[0]+v[0], t[1]+v[1]
		}
		again = append(again, share(t))
	}
	slices.Sort(again)
	s.low, s.high = again[49], again[1949]
	return s
}
