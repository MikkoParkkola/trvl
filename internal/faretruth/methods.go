package faretruth

import (
	"math"
	"slices"
)

// question asks for the cheapest of its options on one search day.
type question struct {
	day     int
	options []option
}

// method answers a question with a price it paid for inside that question.
// It learns prices only through pay and learn and is never given the table.
type method interface {
	answer(q question, pay func(i int) int32) int32
	learn(day int, o option, cents int32)
}

// lower is the cheaper of two fares, either of which may be missing.
func lower(a, b int32) int32 {
	if a == none || b != none && b < a {
		return b
	}
	return a
}

// everything pays for every option.
type everything struct{}

func (everything) learn(int, option, int32) {}

func (everything) answer(q question, pay func(int) int32) int32 {
	best := none
	for i := range q.options {
		best = lower(best, pay(i))
	}
	return best
}

type cacheSetting struct {
	Age    int     // days a price stays usable
	Least  int     // fewest searches for a question
	Margin float64 // stop when the best price is at most this times the next guess
}

func cacheSettings() (all []cacheSetting) {
	for _, age := range []int{1, 2, 3, 5, 7, 14, 21} {
		for least := 1; least <= 4; least++ {
			for step := range 15 {
				all = append(all, cacheSetting{age, least, .5 + .05*float64(step)})
			}
		}
	}
	return all
}

// cache guesses with prices already paid for.
type cache struct {
	cacheSetting
	seen  [][]paidFare // by route and travel day
	sum   [][]float64  // by route and search day
	count [][]int
}

type paidFare struct {
	day   int
	cents int32
}

const roundOff = 1e-6 // of a cent

func newCache(s cacheSetting, routes, days int) *cache {
	m := &cache{cacheSetting: s}
	for range routes {
		m.seen = append(m.seen, make([]paidFare, days+maxLead+1))
		m.sum = append(m.sum, make([]float64, days))
		m.count = append(m.count, make([]int, days))
	}
	return m
}

func (m *cache) learn(day int, o option, cents int32) {
	if cents == none {
		return
	}
	m.seen[o.route][day+o.lead] = paidFare{day, cents}
	m.sum[o.route][day] += float64(cents)
	m.count[o.route][day]++
}

// guess is negative when nothing is known.
func (m *cache) guess(day int, o option) float64 {
	if p := m.seen[o.route][day+o.lead]; p.cents != none && day-p.day <= m.Age {
		return float64(p.cents)
	}
	sum, n := 0.0, 0
	for d := max(0, day-m.Age); d <= day; d++ {
		sum, n = sum+m.sum[o.route][d], n+m.count[o.route][d]
	}
	if n == 0 {
		return -1
	}
	return sum / float64(n)
}

func (m *cache) answer(q question, pay func(int) int32) int32 {
	guesses, order := make([]float64, len(q.options)), make([]int, len(q.options))
	for i, o := range q.options {
		guesses[i], order[i] = m.guess(q.day, o), i
	}
	slices.SortStableFunc(order, func(a, b int) int {
		switch {
		case guesses[a] < guesses[b]:
			return -1
		case guesses[a] > guesses[b]:
			return 1
		}
		return 0
	})
	best, paid := none, make([]int32, 0, len(order))
	for n, i := range order {
		if best != none && n >= m.Least && guesses[i] >= 0 && float64(best) <= m.Margin*guesses[i]+roundOff {
			break
		}
		paid = append(paid, pay(i))
		best = lower(best, paid[n])
	}
	for n, cents := range paid { // only now, so that no guess changes inside a question
		m.learn(q.day, q.options[order[n]], cents)
	}
	return best
}

type modelSetting struct {
	Fade   float64 // what is left of a fare's last surprise after a day
	Memory float64 // days a route's price level is remembered
	Risk   float64 // stop when the summed chance of a clearly cheaper fare is below this
}

func modelSettings() (all []modelSetting) {
	for _, fade := range []float64{.7, .85, .95, 1} {
		for _, memory := range []float64{3, 7, 21, 60} {
			for step := range 24 {
				all = append(all, modelSetting{fade, memory, .02 * math.Pow(50, float64(step)/23)})
			}
		}
	}
	return all
}

const (
	within       = 1.05 // a price up to 5% above the cheapest counts as found
	startSpread  = .35  // of the logarithm of a price, until enough errors are known
	enoughErrors = 30
	slowEffect   = 20 // observations that weigh against a new effect
)

// average moves towards what it is told.
type average struct{ value, weight float64 }

// surprise is a fare paid for and how far its logarithm was above the base then.
type surprise struct {
	paidFare
	above float64
}

// model guesses the logarithm of a price as route level plus an effect of the
// days to departure and one of the weekday, plus what is left of the fare's last surprise.
type model struct {
	modelSetting
	level  []average // by route
	levels []int     // search day of the last change
	lead   [maxLead + 1]average
	week   [7]average
	last   [][]surprise // by route and travel day
	errors [6]average   // squared errors by age of the last price
}

func newModel(s modelSetting, routes, days int) *model {
	m := &model{modelSetting: s, level: make([]average, routes), levels: make([]int, routes)}
	for range routes {
		m.last = append(m.last, make([]surprise, days+maxLead+1))
	}
	return m
}

func (m *model) base(day int, o option) float64 {
	return m.level[o.route].value + m.lead[o.lead].value + m.week[(day+o.lead)%7].value
}

func ageGroup(days int) int {
	switch {
	case days <= 1:
		return days
	case days <= 3:
		return 2
	case days <= 7:
		return 3
	}
	return 4
}

const neverPaid = 5

func (m *model) guess(day int, o option) (value float64, group int, known bool) {
	if m.level[o.route].weight == 0 {
		return 0, neverPaid, false
	}
	value, group = m.base(day, o), neverPaid
	if p := m.last[o.route][day+o.lead]; p.cents != none {
		if group = ageGroup(day - p.day); group == 0 {
			return math.Log(float64(p.cents)), group, true
		}
		value += p.above * math.Pow(m.Fade, float64(day-p.day))
	}
	return value, group, true
}

func (m *model) spread(group int) float64 {
	e := m.errors[group]
	if e.weight < enoughErrors {
		return startSpread
	}
	return max(math.Sqrt(e.value), 1e-6)
}

func (m *model) learn(day int, o option, cents int32) {
	if cents == none {
		return
	}
	price, level := math.Log(float64(cents)), &m.level[o.route]
	lead, week := &m.lead[o.lead], &m.week[(day+o.lead)%7]
	level.weight = level.weight*math.Exp(-float64(day-m.levels[o.route])/m.Memory) + 1
	level.value += (price - lead.value - week.value - level.value) / level.weight
	m.levels[o.route] = day
	for _, effect := range []*average{lead, week} {
		effect.weight++
		effect.value += (price - m.base(day, o)) / (effect.weight + slowEffect)
	}
	m.last[o.route][day+o.lead] = surprise{paidFare{day, cents}, price - m.base(day, o)}
}

func (m *model) answer(q question, pay func(int) int32) int32 {
	type state struct {
		guess, spread float64
		group         int
		paid          bool
		cents         int32
	}
	states, best := make([]state, len(q.options)), none
	var order []int
	buy := func(i int) {
		states[i].paid, states[i].cents = true, pay(i)
		best = lower(best, states[i].cents)
		order = append(order, i)
	}
	for i, o := range q.options {
		guess, group, known := m.guess(q.day, o)
		states[i] = state{guess: guess, group: group, spread: m.spread(group)}
		if !known {
			states[i].group = -1
			buy(i)
		}
	}
	for {
		next, highest, sum := -1, 0.0, 0.0
		for i, s := range states {
			if s.paid {
				continue
			}
			score := -s.guess // without a fare in hand: the lowest guess
			if best != none {
				score = chanceBelow(math.Log(float64(best)/within), s.guess, s.spread)
				sum += score
			}
			if next < 0 || score > highest {
				next, highest = i, score
			}
		}
		if next < 0 || best != none && sum < m.Risk {
			break
		}
		buy(next)
	}
	for _, s := range states { // errors first: learning changes the guesses
		if s.paid && s.cents != none && s.group >= 0 {
			miss, e := math.Log(float64(s.cents))-s.guess, &m.errors[s.group]
			e.weight++
			e.value += (miss*miss - e.value) / e.weight
		}
	}
	for _, i := range order {
		m.learn(q.day, q.options[i], states[i].cents)
	}
	return best
}

func chanceBelow(limit, mean, spread float64) float64 {
	return .5 * math.Erfc((mean-limit)/(spread*math.Sqrt2))
}
