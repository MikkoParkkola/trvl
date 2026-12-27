package faretruth

import (
	"fmt"
	"math"
	"slices"
	"strings"
)

// Report writes the scores as text: for all questions, one-way and return
// questions apart, and each search day.
func Report(days map[string]*Day, offers []Offer) string {
	var b strings.Builder
	part := func(name string, keep func(Offer) bool) {
		var some []Offer
		for _, o := range offers {
			if keep(o) {
				some = append(some, o)
			}
		}
		if len(some) == 0 {
			return
		}
		results := Score(days, some)
		for s, scope := range []string{"dates together", "each date alone", "everything"} {
			r := results[Scope(s)]
			fmt.Fprintf(&b, "%-11s %-15s found %5.1f%% (%d of %d), mean gap with found as 0 %.1f%%, worst %.1f%%, outside %d, unanswered %d, unclear %d\n",
				name, scope, 100*r.Share(), r.Found, r.Asked(), 100*r.MeanGap(), 100*r.WorstGap, r.Outside, r.Unanswered, r.Unclear)
		}
		units := results[ScopeAll].Units
		fmt.Fprintf(&b, "%-11s %d searches, %.1f a question\n", name, units, ratio(float64(units), len(some)))
	}
	part("all", func(Offer) bool { return true })
	part("one way", func(o Offer) bool { return o.Question.Return == "" })
	part("return", func(o Offer) bool { return o.Question.Return != "" })
	var searches []string
	differ, ground := 0, 0.0
	for _, o := range offers {
		searches = append(searches, o.Question.Search)
		ground += o.Ground
		if o.Status == Answered && math.Round(o.Shown) != math.Round(float64(o.Trip.Cost(o.Question))/100) {
			differ++
		}
	}
	slices.Sort(searches)
	for _, day := range slices.Compact(searches) {
		part(day, func(o Offer) bool { return o.Question.Search == day })
	}
	cheaper, saved := advantage(days, offers)
	fmt.Fprintf(&b, "%d shown totals differ from the cost here in whole dollars; the search counted %.0f dollars for other airports\n", differ, ground)
	fmt.Fprintf(&b, "everything beats dates together on %d questions, by %.1f%% on average\n", cheaper, 100*saved)
	return b.String()
}

// advantage says on how many questions the widest scope beats moving both dates
// together, and by how much on average there.
func advantage(days map[string]*Day, offers []Offer) (int, float64) {
	count, sum := 0, 0.0
	for _, o := range offers {
		day, q := days[o.Question.Search], o.Question
		narrow, ok := day.Best(q, ScopeTogether)
		wide, _ := day.Best(q, ScopeAll)
		if ok && wide.Cost(q) < narrow.Cost(q) {
			count++
			sum += 1 - float64(wide.Cost(q))/float64(narrow.Cost(q))
		}
	}
	return count, ratio(sum, count)
}
