package faretruth

import (
	"fmt"
	"math/rand/v2"
	"runtime"
	"slices"
	"sync"
)

const (
	fillDays  = 14  // search days that only fill the memory
	tuneEnd   = 85  // search days before this one choose the settings
	aimTune   = .96 // share of questions within 5% asked while choosing
	aim       = .95 // and asked of the later days
	leastGain = 20  // the model must save one search in this many more than the cache
	decideAt  = 200 // questions a day at which the decision is taken
	resamples = 1000
	moreSeeds = 5
)

type shape struct {
	Name              string
	Options, MaxFirst int // options in a question, latest first travel day
	cities            bool
}

var (
	d7     = shape{"7 days", 7, 24, false}
	d30    = shape{"30 days", 30, 5, false}
	c5     = shape{"5 cities", 5, 30, true}
	shapes = []shape{d7, d30, c5}
)

// questions draws perDay questions for each search day. It looks at the table
// only for the routes sold on the days that fill the memory.
func questions(t *Table, sh shape, perDay int, seed uint64) []question {
	var sold []int
	from := map[int][]int{}
	for r := range t.routes() {
		if slices.ContainsFunc(t.days[:min(fillDays, len(t.days))], func(d int) bool {
			at := r * (maxLead + 1)
			return slices.Max(t.cents[d][at:at+maxLead+1]) != none
		}) {
			sold = append(sold, r)
			from[r/len(t.places)] = append(from[r/len(t.places)], r)
		}
	}
	var starts []int
	for place, routes := range from {
		if len(routes) >= sh.Options {
			starts = append(starts, place)
		}
	}
	slices.Sort(starts)
	if len(sold) == 0 || sh.cities && len(starts) == 0 {
		return nil // nothing sold that fits this shape
	}
	rng := rand.New(rand.NewPCG(seed, uint64(sh.Options*10000+perDay))) // #nosec G404 G115 -- repeatable, not secret; small and positive
	var all []question
	for _, day := range t.days {
		for range perDay {
			q, first := question{day: day}, 1+rng.IntN(sh.MaxFirst)
			if sh.cities {
				routes := from[starts[rng.IntN(len(starts))]]
				for _, i := range rng.Perm(len(routes))[:sh.Options] {
					q.options = append(q.options, option{routes[i], first})
				}
				slices.SortFunc(q.options, func(a, b option) int { return a.route - b.route })
			} else {
				r := sold[rng.IntN(len(sold))]
				for i := range sh.Options {
					q.options = append(q.options, option{r, first + i})
				}
			}
			all = append(all, q)
		}
	}
	return all
}

// tally counts what a method did. The full counts cover only questions with
// every fare recorded, because a gap in the record may not be a real one.
type tally struct {
	Questions, Options, Paid, Priced, Within int
	Over, Worst                              float64
	fullOptions, fullPaid, full, fullWithin  int
}

func (a *tally) add(b tally) {
	a.Questions += b.Questions
	a.Options += b.Options
	a.Paid += b.Paid
	a.Priced += b.Priced
	a.Within += b.Within
	a.Over += b.Over
	a.Worst = max(a.Worst, b.Worst)
	a.fullOptions += b.fullOptions
	a.fullPaid += b.fullPaid
	a.full += b.full
	a.fullWithin += b.fullWithin
}

func total(days []tally) (sum tally) {
	for _, d := range days {
		sum.add(d)
	}
	return sum
}

func share(a, b int) float64 { return float64(a) / float64(max(b, 1)) }

func (a tally) saved() float64  { return share(a.Options-a.Paid, a.Options) }
func (a tally) within() float64 { return share(a.Within, a.Priced) }

// play puts the questions to a method in order and counts, by search day.
func play(m method, t *Table, qs []question) (days []tally) {
	for i, q := range qs {
		if i == 0 || q.day != qs[i-1].day {
			days = append(days, tally{})
		}
		one, best, missing := tally{Questions: 1, Options: len(q.options)}, none, false
		for _, o := range q.options {
			best = lower(best, t.fare(q.day, o))
			missing = missing || t.fare(q.day, o) == none
		}
		got := m.answer(q, func(i int) int32 {
			one.Paid++
			return t.fare(q.day, q.options[i])
		})
		if best != none {
			one.Priced = 1
			one.Worst = float64(got)/float64(best) - 1
			one.Over = one.Worst
			if float64(got) <= within*float64(best) {
				one.Within = 1
			}
		}
		if !missing {
			one.full, one.fullOptions, one.fullPaid, one.fullWithin = 1, one.Options, one.Paid, one.Within
		}
		days[len(days)-1].add(one)
	}
	return days
}

// pick chooses the run that saves most among those accurate enough, or the most
// accurate one when there is none.
func pick(runs []tally) (best int, reached bool) {
	for i, r := range runs {
		ok := r.within() >= aimTune
		switch {
		case i == 0, ok && !reached:
			best, reached = i, ok
		case ok && r.saved() > runs[best].saved(), !ok && !reached && r.within() > runs[best].within():
			best = i
		}
	}
	return best, reached
}

type summary struct {
	Questions, Priced, Searches, Paid  int
	Saved, Within, MeanOver, WorstOver float64
	RecordedQuestions                  int // with a fare for every option
	RecordedSaved, RecordedWithin      float64
	WithinRange                        *[2]float64 `json:",omitempty"`
}

func summarize(t tally) summary {
	return summary{
		Questions: t.Questions, Priced: t.Priced, Searches: t.Options, Paid: t.Paid, Saved: t.saved(), Within: t.within(),
		MeanOver: t.Over / float64(max(t.Priced, 1)), WorstOver: t.Worst,
		RecordedQuestions: t.full, RecordedSaved: share(t.fullOptions-t.fullPaid, t.fullOptions), RecordedWithin: share(t.fullWithin, t.full),
	}
}

type point[S any] struct {
	Setting       S
	Saved, Within float64
}

type choice[S any] struct {
	Setting S
	Reached bool // the accuracy asked while choosing
	Tuning  summary
	Tried   []point[S]
}

type later struct {
	Cache, Model      summary
	Difference        float64 // searches saved, model minus cache
	Weeks, Fortnights [2]float64
	FromEmpty         [2]summary   // cache and model over the whole record, learning included
	OtherQuestions    [][2]float64 // model minus cache, and the lower accuracy of the two
}

type cell struct {
	Shape       string
	PerDay      int
	AskedBefore float64 // share of options already asked for earlier the same day
	Cache       choice[cacheSetting]
	Model       choice[modelSetting]
	Later       *later `json:",omitempty"`
}

// Comparison compares the cache with the model.
type Comparison struct {
	Decision string `json:",omitempty"` // "model", "cache" or "neither"
	Cells    []cell
}

// tune plays every setting on the tuning days and keeps the best.
func tune[S any](t *Table, qs []question, settings []S, build func(S) method) choice[S] {
	runs := make([]tally, len(settings))
	var wait sync.WaitGroup
	slots := make(chan struct{}, runtime.GOMAXPROCS(0))
	for i, s := range settings {
		wait.Add(1)
		slots <- struct{}{}
		go func() {
			defer func() { <-slots; wait.Done() }()
			days := play(build(s), t, qs)
			runs[i] = total(days[min(fillDays, len(days)):])
		}()
	}
	wait.Wait()
	best, reached := pick(runs)
	c := choice[S]{Setting: settings[best], Reached: reached, Tuning: summarize(runs[best])}
	for i, r := range runs {
		c.Tried = append(c.Tried, point[S]{settings[i], r.saved(), r.within()})
	}
	return c
}

// Replay tunes both methods on the first 85 search days and measures them once
// on the days after that, when the table has any.
func Replay(t *Table, seed uint64, volumes []int) Comparison {
	var out Comparison
	for _, sh := range shapes {
		for _, perDay := range volumes {
			qs := questions(t, sh, perDay, seed)
			if qs == nil {
				continue
			}
			first := qs[:min(tuneEnd, len(t.days))*perDay]
			makeCache := func(s cacheSetting) method { return newCache(s, t.routes(), len(t.cents)) }
			makeModel := func(s modelSetting) method { return newModel(s, t.routes(), len(t.cents)) }
			c := cell{
				Shape: sh.Name, PerDay: perDay, AskedBefore: askedBefore(qs),
				Cache: tune(t, first, cacheSettings(), makeCache),
				Model: tune(t, first, modelSettings(), makeModel),
			}
			if len(t.days) > tuneEnd {
				run := func(seed uint64) (cache, model []tally) {
					asked := questions(t, sh, perDay, seed)
					return play(makeCache(c.Cache.Setting), t, asked), play(makeModel(c.Model.Setting), t, asked)
				}
				c.Later = measure(run, seed)
			}
			out.Cells = append(out.Cells, c)
		}
	}
	out.Decision = decision(out.Cells)
	return out
}

// decision looks at the one cell that was named before any result was known.
func decision(cells []cell) string {
	for _, c := range cells {
		if c.Shape == d7.Name && c.PerDay == decideAt && c.Later != nil {
			return decide(*c.Later)
		}
	}
	return ""
}

func measure(run func(seed uint64) (cache, model []tally), seed uint64) *later {
	cacheAll, modelAll := run(seed)
	cache, model := cacheAll[tuneEnd:], modelAll[tuneEnd:]
	over := func(days []tally, idx []int) (sum tally) {
		for _, i := range idx {
			sum.add(days[i])
		}
		return sum
	}
	l := &later{Cache: summarize(total(cache)), Model: summarize(total(model))}
	l.FromEmpty = [2]summary{summarize(total(cacheAll)), summarize(total(modelAll))}
	l.Difference = l.Model.Saved - l.Cache.Saved
	gain := func(idx []int) float64 { return over(model, idx).saved() - over(cache, idx).saved() }
	l.Weeks, l.Fortnights = blockRange(len(cache), 7, seed, gain), blockRange(len(cache), 14, seed, gain)
	for s, days := range map[*summary][]tally{&l.Cache: cache, &l.Model: model} {
		r := blockRange(len(days), 7, seed, func(idx []int) float64 { return over(days, idx).within() })
		s.WithinRange = &r
	}
	for i := range moreSeeds {
		c, m := run(seed + uint64(i) + 1)
		x, y := total(c[tuneEnd:]), total(m[tuneEnd:])
		l.OtherQuestions = append(l.OtherQuestions, [2]float64{y.saved() - x.saved(), min(x.within(), y.within())})
	}
	return l
}

func decide(l later) string {
	switch cache, model := l.Cache.Within >= aim, l.Model.Within >= aim; {
	case !cache && !model:
		return "neither"
	case model && (!cache || leastGain*(l.Cache.Paid-l.Model.Paid) >= l.Cache.Searches && l.Weeks[0] > 0):
		return "model"
	}
	return "cache"
}

// blockRange is the middle 95% of a figure when runs of days in a row are drawn
// again and again. It describes the spread; the memory is not replayed.
func blockRange(days, block int, seed uint64, figure func(days []int) float64) [2]float64 {
	block = min(block, days)
	rng := rand.New(rand.NewPCG(seed, uint64(block))) // #nosec G404 G115 -- repeatable, not secret; small and positive
	values := make([]float64, resamples)
	for i := range values {
		idx := make([]int, 0, days+block)
		for len(idx) < days {
			at := rng.IntN(days - block + 1)
			for d := range block {
				idx = append(idx, at+d)
			}
		}
		values[i] = figure(idx[:days])
	}
	slices.Sort(values)
	return [2]float64{values[resamples*25/1000], values[resamples*975/1000-1]}
}

func askedBefore(qs []question) float64 {
	seen, repeated, all := map[string]bool{}, 0, 0
	for _, q := range qs {
		for _, o := range q.options {
			key := fmt.Sprint(q.day, o)
			if seen[key] {
				repeated++
			}
			seen[key] = true
			all++
		}
	}
	return share(repeated, all)
}
