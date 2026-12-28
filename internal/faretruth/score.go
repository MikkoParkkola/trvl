package faretruth

import "slices"

// Status says what a search gave for a question.
type Status string

// What a search can give.
const (
	Answered   Status = "answered"
	Unanswered Status = "unanswered" // no trip at all
	Unclear    Status = "unclear"    // a trip whose tickets could not be told for certain
)

// Offer is what a search offered first for a question.
type Offer struct {
	Question Question
	Status   Status
	Trip     Trip
	Units    int     // how much of its budget the search used
	Ground   float64 // the search's own cost of getting to another airport, for comparison only
	Shown    float64 // the total the search showed, likewise
}

// Result counts offers against the cheapest trips of one scope.
type Result struct {
	Found, Missed, Outside, Unanswered, Unclear int
	Units                                       int
	WorstGap, gaps                              float64
}

// Share is the part of all questions for which the cheapest trip was offered.
func (r Result) Share() float64 {
	return ratio(float64(r.Found), r.Asked())
}

// Asked is the number of questions.
func (r Result) Asked() int { return r.Found + r.Missed + r.Outside + r.Unanswered + r.Unclear }

// MeanGap is how far the offers inside the scope lie above the cheapest, on
// average, with a found trip as 0.
func (r Result) MeanGap() float64 { return ratio(r.gaps, r.Found+r.Missed) }

func ratio(sum float64, n int) float64 {
	if n == 0 {
		return 0
	}
	return sum / float64(n)
}

// Score compares offers with the truth. An offer the scope does not allow is
// counted as outside it, never as found or missed.
func Score(days map[string]*Day, offers []Offer) map[Scope]Result {
	results := map[Scope]Result{}
	for _, s := range []Scope{ScopeTogether, ScopeDates, ScopeAll} {
		var r Result
		for _, o := range offers {
			r.Units += o.Units
			switch o.Status {
			case Answered:
				r.add(days[o.Question.Search], o, s)
			case Unanswered:
				r.Unanswered++
			default:
				r.Unclear++
			}
		}
		results[s] = r
	}
	return results
}

func (r *Result) add(day *Day, o Offer, s Scope) {
	best, ok := day.Best(o.Question, s)
	cost := o.Trip.Cost(o.Question)
	if !ok || !day.holds(o.Question, s, o.Trip) {
		r.Outside++
		return
	}
	truth := best.Cost(o.Question)
	gap := float64(cost-truth) / float64(truth)
	r.gaps += gap
	r.WorstGap = max(r.WorstGap, gap)
	if cost <= truth {
		r.Found++
	} else {
		r.Missed++
	}
}

// holds says whether a trip is one that the scope allows, flown in its order
// with tickets of this day.
func (d *Day) holds(q Question, s Scope, t Trip) bool {
	in := func(way []Ticket, from, to, date string, first, last int) bool {
		return slices.ContainsFunc(d.ways(from, to, date, s, first, last), func(w []Ticket) bool { return slices.Equal(w, way) })
	}
	if q.Return == "" {
		return len(t.Back) == 0 && in(t.Out, q.From, q.To, q.Depart, -flexDays, flexDays)
	}
	if len(t.Out) == 0 || len(t.Back) == 0 || !t.Out[0].timed() || !t.Back[0].timed() || t.Back[0].Dep <= t.Out[len(t.Out)-1].Arr {
		return false
	}
	if s != ScopeTogether {
		return in(t.Out, q.From, q.To, q.Depart, -flexDays, flexDays) && in(t.Back, q.To, q.From, q.Return, -flexDays, flexDays)
	}
	for shift := -flexDays; shift <= flexDays; shift++ {
		if in(t.Out, q.From, q.To, q.Depart, shift, shift) && in(t.Back, q.To, q.From, q.Return, shift, shift) {
			return true
		}
	}
	return false
}
