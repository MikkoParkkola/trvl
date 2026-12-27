package faretruth

import (
	"fmt"
	"math/rand"
	"strings"
	"testing"
	"time"
)

const hour = int64(3600)

// at gives the instant of an hour on a day of June 2022.
func at(day int, h float64) int64 {
	return time.Date(2022, 6, day, 0, 0, 0, 0, time.UTC).Unix() + int64(h*float64(hour))
}

func date(day int) string { return fmt.Sprintf("2022-06-%02d", day) }

func ticket(from, to string, day int, dep, arr float64, cents int64) Ticket {
	return Ticket{From: from, To: to, Date: date(day), Dep: at(day, dep), Arr: at(day, arr), Cents: cents}
}

// allowed is the rule check, written apart from the search it checks.
func allowed(q Question, s Scope, t Trip) bool {
	near := func(asked, got string) bool {
		if asked == got {
			return true
		}
		for _, city := range []string{"JFK LGA EWR", "SFO OAK"} {
			if s == ScopeAll && strings.Contains(city, asked) && strings.Contains(city, got) {
				return true
			}
		}
		return false
	}
	shift := func(asked, got string) int {
		a, _ := time.Parse(time.DateOnly, asked)
		b, _ := time.Parse(time.DateOnly, got)
		return int(b.Sub(a).Hours() / 24)
	}
	direction := func(from, to, day string, legs []Ticket) (int, bool) {
		if len(legs) == 0 || len(legs) > 2 || !near(from, legs[0].From) || !near(to, legs[len(legs)-1].To) {
			return 0, false
		}
		if len(legs) == 2 {
			wait := legs[1].Dep - legs[0].Arr
			if s != ScopeAll || !hasTimes(legs) || legs[0].To != legs[1].From || wait < 3*hour || wait > 12*hour {
				return 0, false
			}
		}
		d := shift(day, legs[0].Date)
		return d, d >= -3 && d <= 3
	}
	out, ok := direction(q.From, q.To, q.Depart, t.Out)
	if !ok || q.Return == "" {
		return ok && len(t.Back) == 0
	}
	back, ok := direction(q.To, q.From, q.Return, t.Back)
	return ok && (s != ScopeTogether || out == back) && hasTimes(t.Out) && hasTimes(t.Back) &&
		t.Back[0].Dep > t.Out[len(t.Out)-1].Arr
}

func hasTimes(legs []Ticket) bool {
	for _, l := range legs {
		if l.Dep == 0 || l.Arr == 0 {
			return false
		}
	}
	return true
}

// price adds up a trip apart from Cost, which the search uses too.
func price(q Question, t Trip) int64 {
	var sum int64
	for _, l := range append(append([]Ticket{}, t.Out...), t.Back...) {
		sum += l.Cents
	}
	ends := [][2]string{{t.Out[0].From, q.From}, {t.Out[len(t.Out)-1].To, q.To}}
	if len(t.Back) > 0 {
		ends = append(ends, [2]string{t.Back[0].From, q.To}, [2]string{t.Back[len(t.Back)-1].To, q.From})
	}
	for _, e := range ends {
		if e[0] != e[1] {
			sum += 2500
		}
	}
	return sum
}

// everyTrip tries every combination of the raw tickets.
func everyTrip(raw []Ticket, q Question, s Scope) (int64, bool) {
	var ways [][]Ticket
	for _, a := range raw {
		ways = append(ways, []Ticket{a})
		for _, b := range raw {
			ways = append(ways, []Ticket{a, b})
		}
	}
	best, found := int64(0), false
	try := func(t Trip) {
		if allowed(q, s, t) {
			if c := price(q, t); !found || c < best {
				best, found = c, true
			}
		}
	}
	oneWay := Question{From: q.From, To: q.To, Depart: q.Depart}
	home := Question{From: q.To, To: q.From, Depart: q.Return}
	var outs, backs [][]Ticket
	for _, w := range ways {
		if allowed(oneWay, s, Trip{Out: w}) {
			outs = append(outs, w)
		}
		if q.Return != "" && allowed(home, s, Trip{Out: w}) {
			backs = append(backs, w)
		}
	}
	for _, o := range outs {
		if q.Return == "" {
			try(Trip{Out: o})
		}
		for _, b := range backs {
			try(Trip{Out: o, Back: b})
		}
	}
	return best, found
}

func check(t *testing.T, name string, raw []Ticket, q Question) {
	t.Helper()
	day := roundTrip(t, raw)
	for _, s := range []Scope{ScopeTogether, ScopeDates, ScopeAll} {
		want, exists := everyTrip(raw, q, s)
		got, ok := day.Best(q, s)
		if ok != exists {
			t.Fatalf("%s, scope %v: found=%v, a trip exists=%v", name, s, ok, exists)
		}
		if ok && (price(q, got) != want || got.Cost(q) != want || !allowed(q, s, got)) {
			t.Fatalf("%s, scope %v: cost %d for %+v, want %d and an allowed trip", name, s, got.Cost(q), got, want)
		}
	}
}

func TestBest_NamedWorlds(t *testing.T) {
	oneWay := Question{From: "JFK", To: "LAX", Depart: date(10)}
	ret := Question{From: "JFK", To: "LAX", Depart: date(10), Return: date(14)}
	direct := ticket("JFK", "LAX", 10, 8, 14, 50000)
	first := ticket("JFK", "ORD", 10, 8, 10, 10000)
	noTime := ticket("JFK", "LAX", 10, 0, 0, 20000)
	noTime.Dep, noTime.Arr = 0, 0
	tests := []struct {
		name string
		raw  []Ticket
		q    Question
		all  int64 // cheapest under every rule, 0 when there is none
	}{
		{"direct only", []Ticket{direct}, oneWay, 50000},
		{"change of 3 hours", []Ticket{direct, first, ticket("ORD", "LAX", 10, 13, 17, 10000)}, oneWay, 20000},
		{"change one minute too short", []Ticket{direct, first, ticket("ORD", "LAX", 10, 13-1.0/60, 17, 10000)}, oneWay, 50000},
		{"change of 12 hours", []Ticket{direct, first, ticket("ORD", "LAX", 10, 22, 25, 10000)}, oneWay, 20000},
		{"change one minute too long", []Ticket{direct, first, ticket("ORD", "LAX", 10, 22+1.0/60, 25, 10000)}, oneWay, 50000},
		{"change across midnight", []Ticket{direct, ticket("JFK", "ORD", 10, 20, 22, 10000), ticket("ORD", "LAX", 11, 6, 9, 10000)}, oneWay, 20000},
		{"only the later, dearer first flight connects", []Ticket{ticket("JFK", "ORD", 10, 7, 9, 5000), first, ticket("ORD", "LAX", 10, 22, 25, 10000)}, oneWay, 20000},
		{"other airport is cheaper", []Ticket{direct, ticket("EWR", "LAX", 10, 8, 14, 40000)}, oneWay, 42500},
		{"other airport costs too much", []Ticket{direct, ticket("EWR", "LAX", 10, 8, 14, 48000)}, oneWay, 50000},
		{"no time, one way", []Ticket{direct, noTime}, oneWay, 20000},
		{"no time, return", []Ticket{direct, noTime, ticket("LAX", "JFK", 14, 8, 16, 10000)}, ret, 60000},
		{"return leaves before landing", []Ticket{ticket("JFK", "LAX", 13, 8, 14, 1000), ticket("LAX", "JFK", 13, 9, 17, 1000)}, ret, 0},
		{"return day moved alone", []Ticket{direct, ticket("LAX", "JFK", 14, 8, 16, 30000), ticket("LAX", "JFK", 16, 8, 16, 10000)}, ret, 60000},
		{"tie", []Ticket{direct, ticket("JFK", "LAX", 11, 8, 14, 50000)}, oneWay, 50000},
		{"tie with a change that is too short", []Ticket{first, ticket("ORD", "LAX", 10, 12, 16, 40000), direct}, oneWay, 50000},
		{"no landing time before a return", []Ticket{direct, {From: "JFK", To: "LAX", Date: date(10), Arr: at(10, 14), Cents: 100}, ticket("LAX", "JFK", 14, 8, 16, 10000)}, ret, 60000},
		{"four days off", []Ticket{ticket("JFK", "LAX", 14, 8, 14, 1000)}, oneWay, 0},
		{"no ticket", nil, oneWay, 0},
	}
	for _, tt := range tests {
		check(t, tt.name, tt.raw, tt.q)
		got, ok := roundTrip(t, tt.raw).Best(tt.q, ScopeAll)
		if ok != (tt.all != 0) || ok && got.Cost(tt.q) != tt.all {
			t.Errorf("%s: found=%v cost=%d, want %d", tt.name, ok, got.Cost(tt.q), tt.all)
		}
	}
}

func TestBest_RandomWorldsMatchTryingEverything(t *testing.T) {
	rng := rand.New(rand.NewSource(11662))
	places := []string{"JFK", "EWR", "ORD", "SFO", "OAK"}
	answered := 0
	for world := range 300 {
		var raw []Ticket
		for range 26 {
			from, to := places[rng.Intn(5)], places[rng.Intn(5)]
			if from == to {
				continue
			}
			dep := float64(rng.Intn(24))
			tk := ticket(from, to, 6+rng.Intn(12), dep, dep+float64(2+rng.Intn(6)), int64(1000*(1+rng.Intn(40))))
			if rng.Intn(12) == 0 {
				tk.Arr = 0
			}
			if rng.Intn(12) == 0 {
				tk.Dep = 0
			}
			raw = append(raw, tk)
		}
		q := Question{From: "JFK", To: "SFO", Depart: date(10)}
		if world%2 == 1 {
			q.Return = date(13)
		}
		check(t, fmt.Sprintf("world %d", world), raw, q)
		if _, ok := everyTrip(raw, q, ScopeAll); ok {
			answered++
		}
	}
	if answered < 100 {
		t.Fatalf("only %d of 300 worlds hold a trip: the test proves too little", answered)
	}
}
