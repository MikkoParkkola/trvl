package faretruth

import (
	"bytes"
	"encoding/json"
	"math"
	"math/rand/v2"
	"reflect"
	"slices"
	"testing"
	"time"
)

var six = []string{"ATL", "BOS", "CLT", "DEN", "DFW", "DTW"}

func newCacheSized(s cacheSetting, t *Table) *cache { return newCache(s, t.routes(), len(t.cents)) }
func newModelSized(s modelSetting, t *Table) *model { return newModel(s, t.routes(), len(t.cents)) }

// world makes a table from a price rule; a price of none leaves the fare out.
func world(days int, price func(day, route, lead int) int32) *Table {
	t := newTable(time.Date(2022, 5, 2, 0, 0, 0, 0, time.UTC), six)
	for d := range days {
		t.addDay(d)
		for r := range len(six) * len(six) {
			if r/len(six) == r%len(six) {
				continue
			}
			for lead := range maxLead + 1 {
				t.set(d, option{r, lead}, price(d, r, lead))
			}
		}
	}
	return t
}

// ask plays one question and returns the leads paid for, in order, and the answer.
func ask(m method, t *Table, day, route int, leads ...int) (paid []int, answer int32) {
	q := question{day: day}
	for _, l := range leads {
		q.options = append(q.options, option{route, l})
	}
	answer = m.answer(q, func(i int) int32 {
		paid = append(paid, leads[i])
		return t.fare(day, q.options[i])
	})
	return paid, answer
}

func bothMethods(t *Table) map[string]method {
	return map[string]method{
		"cache": newCacheSized(cacheSetting{Age: 7, Least: 1, Margin: 1}, t),
		"model": newModelSized(modelSetting{Fade: .85, Memory: 7, Risk: .2}, t),
	}
}

func TestAllPaysEverythingAndIsRight(t *testing.T) {
	table := world(20, func(d, r, l int) int32 { return int32(10000 + 100*((d*7+r*3+l*5)%11)) })
	sum := total(play(everything{}, table, questions(table, d7, 20, 1)))
	if sum.Paid != sum.Options || sum.Within != sum.Priced || sum.Over != 0 || sum.Priced != 400 {
		t.Errorf("paying for everything must save nothing and miss nothing: %+v", sum)
	}
}

func TestCacheByHand(t *testing.T) {
	prices := map[[2]int]int32{ // search day, travel day: dollars
		{0, 10}: 100, {0, 11}: 200, {0, 12}: 300,
		{1, 10}: 120, {1, 11}: 190, {1, 12}: 310,
		{3, 10}: 220, {3, 11}: 210, {3, 12}: 150,
	}
	table := world(9, func(d, _, l int) int32 { return prices[[2]int{d, d + l}] * 100 })
	const r = 1
	m := newCacheSized(cacheSetting{Age: 2, Least: 1, Margin: 1.2}, table)
	check := func(what string, day int, wantTravel []int, want int32) {
		t.Helper()
		paid, got := ask(m, table, day, r, 10-day, 11-day, 12-day)
		for i := range paid {
			paid[i] += day
		}
		if !slices.Equal(paid, wantTravel) || got != want*100 {
			t.Errorf("%s: paid for %v, answer %d; want %v, %d", what, paid, got, wantTravel, want*100)
		}
	}
	check("nothing known: learning is paid for", 0, []int{10, 11, 12}, 100)
	// Guesses 100, 200, 300; 120 is at most 1.2 x 200.
	check("one payment is enough", 1, []int{10}, 120)
	// Day 10 was seen exactly two days ago at 120. The others are too old and take
	// the route's mean of the last two days, also 120. Only 150 is left at the end.
	check("too old falls back to the route", 3, []int{10, 11, 12}, 150)

	edge := newCacheSized(cacheSetting{Age: 14, Least: 1, Margin: 1.2}, table)
	edge.learn(0, option{r, 10}, 10000)
	edge.learn(0, option{r, 11}, 10000)
	if paid, _ := ask(edge, table, 1, r, 9, 10); len(paid) != 1 {
		t.Errorf("120 against 1.2 x 100 must stop, paid for %v", paid)
	}
	twice := newCacheSized(cacheSetting{Age: 14, Least: 2, Margin: 1.2}, table)
	twice.learn(0, option{r, 10}, 10000)
	twice.learn(0, option{r, 11}, 90000)
	if paid, _ := ask(twice, table, 1, r, 9, 10); len(paid) != 2 {
		t.Errorf("at least two payments asked, paid for %v", paid)
	}
}

func TestCacheForgetsAfterItsAge(t *testing.T) {
	m := newCacheSized(cacheSetting{Age: 2, Least: 1, Margin: 1}, world(9, func(_, _, _ int) int32 { return none }))
	m.learn(0, option{1, 10}, 5000)
	m.learn(2, option{1, 40}, 9000)
	if two, three := m.guess(2, option{1, 8}), m.guess(3, option{1, 7}); two != 5000 || three != 9000 {
		t.Errorf("guess after two days %v, after three %v; want its own 5000, then the route's 9000", two, three)
	}
}

func TestModelRemembersAndStops(t *testing.T) {
	table := world(3, func(_, _, _ int) int32 { return 10000 })
	m := newModelSized(modelSetting{Fade: .5, Memory: 7, Risk: .5}, table)
	m.learn(0, option{1, 10}, 10000)
	m.learn(0, option{1, 11}, 20000)
	for lead, want := range map[int]float64{10: 10000, 11: 20000} {
		if g, group, known := m.guess(0, option{1, lead}); !known || group != 0 || math.Abs(g-math.Log(want)) > 1e-9 {
			t.Errorf("a fare just paid for is guessed at %.0f, want %.0f", math.Exp(g), want)
		}
	}
	above := math.Log(20000) - m.base(0, option{1, 11})
	next, group, _ := m.guess(2, option{1, 9})
	if left := next - m.base(2, option{1, 9}); group != 2 || math.Abs(left-above/4) > 1e-9 {
		t.Errorf("after two days a quarter of the surprise must be left on top of today's base, got %v of %v", left, above)
	}
	// With equal guesses the other fare is over 5% cheaper with chance
	// Phi(ln(1/1.05)/0.35) = 0.445: below a risk of 0.5, above one of 0.4.
	for risk, want := range map[float64]int{.5: 1, .4: 2} {
		m := newModelSized(modelSetting{Fade: 1, Memory: 7, Risk: risk}, table)
		m.learn(0, option{1, 10}, 10000)
		if paid, _ := ask(m, table, 0, 1, 20, 21); len(paid) != want {
			t.Errorf("risk %v: paid for %v, want %d", risk, paid, want)
		}
	}
}

func TestNoFareIsPaidForAndNeverAnAnswer(t *testing.T) {
	table := world(3, func(_, _, l int) int32 {
		if l == 5 {
			return none
		}
		return 10000
	})
	for name, m := range bothMethods(table) {
		m.learn(0, option{1, 5}, 5000) // looks cheapest
		m.learn(0, option{1, 6}, 10000)
		m.learn(0, option{1, 7}, 10000)
		if paid, got := ask(m, table, 0, 1, 5, 6, 7); got != 10000 || len(paid) < 2 || paid[0] != 5 {
			t.Errorf("%s: paid for %v, answer %d", name, paid, got)
		}
		if _, got := ask(m, table, 0, 1, 5); got != none {
			t.Errorf("%s: an answer without a fare: %d", name, got)
		}
	}
}

func TestUnpaidPricesAreNeverSeen(t *testing.T) {
	rng := rand.New(rand.NewPCG(3, 3))
	table := world(30, func(_, r, l int) int32 { return int32(8000 + 300*(r%5) + 40*l + rng.IntN(4000)) })
	type payment struct{ question, option int }
	for _, sh := range shapes {
		asked := questions(table, sh, 15, 5)
		for name := range bothMethods(table) {
			run := func(on *Table) (order []payment, answers []int32) {
				m := bothMethods(on)[name]
				for i, q := range asked {
					answers = append(answers, m.answer(q, func(o int) int32 {
						order = append(order, payment{i, o})
						return on.fare(q.day, q.options[o])
					}))
				}
				return order, answers
			}
			order, answers := run(table)
			seen := map[[3]int]bool{}
			for _, p := range order {
				q := asked[p.question]
				seen[[3]int{q.day, q.options[p.option].route, q.options[p.option].lead}] = true
			}
			hidden := 0
			for _, q := range asked {
				for _, o := range q.options {
					if !seen[[3]int{q.day, o.route, o.lead}] {
						hidden++
					}
				}
			}
			if hidden == 0 {
				t.Fatalf("%s, %s: everything was paid for; the test shows nothing", sh.Name, name)
			}
			order2, answers2 := run(world(30, func(d, r, l int) int32 {
				if seen[[3]int{d, r, l}] {
					return table.fare(d, option{r, l})
				}
				return 1
			}))
			if !reflect.DeepEqual(order, order2) || !slices.Equal(answers, answers2) {
				t.Errorf("%s, %s: behaviour depends on prices nobody paid for", sh.Name, name)
			}
		}
	}
}

func TestModelLearnsAPlainPattern(t *testing.T) {
	// Price = route x weekday x days to departure, without noise.
	table := world(60, func(d, r, l int) int32 {
		week := []float64{0, .3, .1, .4, .2, .5, .6}[(d+l)%7]
		return int32(10000 * math.Exp(.1*float64(r%6)+week+.4/float64(1+l)))
	})
	m := newModelSized(modelSetting{Fade: .85, Memory: 21, Risk: .1}, table)
	end := total(play(m, table, questions(table, d7, 100, 2))[40:])
	if end.Within != end.Priced || end.saved() < .85 { // one search of seven saves .857
		t.Errorf("%.3f saved, %d of %d right; want at least .85 and all", end.saved(), end.Within, end.Priced)
	}
}

func TestCoinPricesGiveTheAccuracyOfChance(t *testing.T) {
	// Each fare is 100 or 200 by a coin that says nothing beforehand. This setting
	// pays for exactly two of seven. It has the cheapest price if one of the two is
	// 100 (3 in 4) or all seven are 200 (1 in 128): together 0.758.
	rng := rand.New(rand.NewPCG(9, 9))
	table := world(60, func(_, _, _ int) int32 { return int32(10000 + 10000*rng.IntN(2)) })
	m := newCacheSized(cacheSetting{Age: 0, Least: 2, Margin: 100}, table)
	paid, right, asked := 0, 0, 0
	for d := range 60 {
		for r := 1; r < 6; r++ {
			m.learn(d, option{r, 40}, 15000) // one guess for all seven
			first := 1 + rng.IntN(20)
			leads := []int{first, first + 1, first + 2, first + 3, first + 4, first + 5, first + 6}
			best := int32(math.MaxInt32)
			for _, l := range leads {
				best = min(best, table.fare(d, option{r, l}))
			}
			n, got := ask(m, table, d, r, leads...)
			paid, asked = paid+len(n), asked+1
			if got == best {
				right++
			}
		}
	}
	if share := float64(right) / float64(asked); paid != 2*asked || math.Abs(share-.758) > .075 {
		t.Errorf("paid %d for %d questions, right %.3f; want 2 each and about .758", paid, asked, share)
	}
}

func TestQuestions(t *testing.T) {
	table := world(20, func(d, r, _ int) int32 {
		if r == 1 && d < fillDays { // ATL to BOS starts later; nobody can know that yet
			return none
		}
		return 10000
	})
	for _, sh := range shapes {
		qs := questions(table, sh, 50, 7)
		if len(qs) != 50*20 {
			t.Fatalf("%s: %d questions, want 1000", sh.Name, len(qs))
		}
		for _, q := range qs {
			if len(q.options) != sh.Options {
				t.Fatalf("%s: %d options", sh.Name, len(q.options))
			}
			first, used := q.options[0], map[option]bool{}
			for i, o := range q.options {
				if used[o] || o.route == 1 || o.lead < 1 {
					t.Fatalf("%s: options %v", sh.Name, q.options)
				}
				used[o] = true
				if sh == c5 {
					if o.lead != first.lead || o.route/len(six) != first.route/len(six) {
						t.Fatalf("one start, one day: %v", q.options)
					}
				} else if o.route != first.route || o.lead != first.lead+i {
					t.Fatalf("%s: one route, days in a row: %v", sh.Name, q.options)
				}
			}
		}
		if !reflect.DeepEqual(qs, questions(table, sh, 50, 7)) || reflect.DeepEqual(qs, questions(table, sh, 50, 8)) {
			t.Errorf("%s: the seed alone must decide the questions", sh.Name)
		}
	}
}

func TestReportIsTunedOnTheFirstPartOnly(t *testing.T) {
	build := func(later int32) *Table {
		rng := rand.New(rand.NewPCG(1, 1))
		return world(100, func(d, r, l int) int32 {
			c := int32(9000+500*(r%4)) + rng.Int32N(3000)
			if d >= tuneEnd {
				c = c*later + int32(l)*137%4001*(later-1)
			}
			return c
		})
	}
	volumes := []int{5}
	a, b := Replay(build(1), 1, volumes), Replay(build(3), 1, volumes)
	if len(a.Cells) != 3 || a.Cells[0].Later == nil {
		t.Fatalf("want three shapes with a later part: %+v", a)
	}
	if n, all := a.Cells[0].Later.Cache.Questions, a.Cells[0].Later.FromEmpty[0].Questions; n != 5*(100-tuneEnd) || all != 5*100 {
		t.Errorf("%d later questions and %d in all, want 75 and 500", n, all)
	}
	for i := range a.Cells {
		x, y := a.Cells[i], b.Cells[i]
		if !reflect.DeepEqual(x.Cache, y.Cache) || !reflect.DeepEqual(x.Model, y.Model) {
			t.Errorf("%s: later prices changed the tuning", x.Shape)
		}
		if reflect.DeepEqual(x.Later, y.Later) {
			t.Errorf("%s: later prices changed nothing at all", x.Shape)
		}
	}
	first, _ := json.Marshal(a)
	again, _ := json.Marshal(Replay(build(1), 1, volumes))
	if !bytes.Equal(first, again) {
		t.Error("same seed, different report")
	}
	cut := build(1)
	cut.days = cut.days[:tuneEnd]
	half := Replay(cut, 1, volumes)
	if half.Cells[0].Later != nil || !reflect.DeepEqual(half.Cells[0].Cache, a.Cells[0].Cache) {
		t.Error("a table of the first 85 days must give the same tuning and no later part")
	}
}

func TestPick(t *testing.T) {
	runs := []tally{
		{Options: 100, Paid: 10, Priced: 100, Within: 95}, // saves most, not accurate enough
		{Options: 100, Paid: 40, Priced: 100, Within: 96},
		{Options: 100, Paid: 30, Priced: 100, Within: 96},
		{Options: 100, Paid: 100, Priced: 100, Within: 100},
	}
	if i, ok := pick(runs); i != 2 || !ok {
		t.Errorf("picked %d, %v; want 2", i, ok)
	}
	if i, ok := pick(runs[:1]); i != 0 || ok {
		t.Errorf("picked %d, %v; want the most accurate, marked as short", i, ok)
	}
}

func TestDecision(t *testing.T) {
	for _, c := range []struct {
		name         string
		cache, model float64
		fewer        int // searches of 1,000
		low          float64
		want         string
	}{
		{"exactly five points better", .95, .96, 50, .01, "model"},
		{"just short of five points", .95, .96, 49, .01, "cache"},
		{"not certain", .95, .96, 80, 0, "cache"},
		{"model misses", .95, .949, 200, .1, "cache"},
		{"cache misses", .949, .95, -100, -.2, "model"},
		{"both miss", .9, .9, 200, .1, "neither"},
	} {
		l := &later{
			Cache: summary{Within: c.cache, Searches: 1000, Paid: 700},
			Model: summary{Within: c.model, Searches: 1000, Paid: 700 - c.fewer},
			Weeks: [2]float64{c.low, 1},
		}
		at := cell{Shape: d7.Name, PerDay: decideAt, Later: l}
		if got := decision([]cell{{Shape: d30.Name, PerDay: decideAt, Later: l}, at}); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
		at.PerDay = 5
		if got := decision([]cell{at}); got != "" {
			t.Errorf("%s: decided %q on another cell", c.name, got)
		}
	}
}

func TestRangeResamplesWholeBlocks(t *testing.T) {
	mean := func(v []float64) func(days []int) float64 {
		return func(days []int) float64 {
			sum := 0.0
			for _, d := range days {
				sum += v[d]
			}
			return sum / float64(len(days))
		}
	}
	flat, runs := make([]float64, 42), make([]float64, 42)
	for i := range runs {
		flat[i], runs[i] = .1, float64(i/21) // three weeks of 0, then three of 1
	}
	if r := blockRange(42, 7, 1, mean(flat)); math.Abs(r[0]-.1) > 1e-9 || math.Abs(r[1]-.1) > 1e-9 {
		t.Errorf("no difference between days, yet a range: %v", r)
	}
	day, week := blockRange(42, 1, 1, mean(runs)), blockRange(42, 7, 1, mean(runs))
	if week[1]-week[0] < 1.5*(day[1]-day[0]) {
		t.Errorf("days that move together must widen the range: %v against %v", week, day)
	}
}
