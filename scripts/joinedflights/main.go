// Command joinedflights tests whether two separate nonstop tickets would have
// been cheaper than one ticket in summer 2022, after bag fees and after what
// really went wrong. docs/joined-flights.md holds the rules, written before
// the first score, and says where the data comes from.
//
//	go run ./scripts/joinedflights fares.csv folder-with-flight-records
package main

import (
	"fmt"
	"io"
	"maps"
	"os"
	"slices"
	"strings"
)

func main() {
	if len(os.Args) != 3 {
		_, _ = fmt.Fprintln(os.Stderr, "usage: joinedflights fares.csv flight-records-folder")
		os.Exit(2)
	}
	d, err := load(os.Args[1], os.Args[2])
	if err != nil {
		_, _ = fmt.Fprintln(os.Stderr, "joinedflights:", err)
		os.Exit(1)
	}
	report(os.Stdout, d)
}

func yes(b bool, word, other string) string {
	if b {
		return word
	}
	return other
}

func report(w io.Writer, d *data) {
	names := []string{"small bag", "cabin bag", "checked bag"}
	_, _ = fmt.Fprintf(w, "Fares left out because the airline has no fee in the table: %d\n\n", d.unpriced)
	_, _ = fmt.Fprintln(w, "| Rule | Traveller | Bags paid | Case | Saving | 95% range | Fare and bags only | Offered | Mean saving then | Ended dearer | Mean loss then |")
	_, _ = fmt.Fprintln(w, "| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |")
	var main, hard [3]int // settings, out of 2, with the whole range above zero
	plain := map[setting][]outcome{}
	gains := ""
	for _, priced := range []bool{false, true} {
		for who := smallBag; who <= checkedBag; who++ {
			for i := range 4 {
				s := setting{who: who, atAirport: i&1 == 1, hard: i&2 == 2, priced: priced}
				all := d.score(s)
				r := summarise(all)
				var paid, pickPaid, loss, gain float64
				offered, dearer := 0, 0
				for _, o := range all {
					paid, pickPaid = paid+o.paid, pickPaid+o.pickPaid
					if o.offered {
						offered++
						gain += o.single - o.pick
						if o.pick > o.single {
							dearer++
							loss += o.pick - o.single
						}
					}
				}
				_, _ = fmt.Fprintf(w, "| %s | %s | %s | %s | %.2f%% | %.2f%% to %.2f%% | %.2f%% | %.1f%% of %d | $%.0f | %.1f%% | $%.0f |\n",
					yes(priced, "priced risk", "three hours"), names[who], yes(s.atAirport, "airport", "booking"), yes(s.hard, "hard", "main"),
					100*r.saving, 100*r.low, 100*r.high, 100*(1-pickPaid/paid),
					100*float64(offered)/float64(max(len(all), 1)), len(all), gain/float64(max(offered, 1)), 100*float64(dearer)/float64(max(offered, 1)), loss/float64(max(dearer, 1)))
				same := s
				same.priced = false
				if priced {
					g := summarise(against(plain[same], all))
					gains += fmt.Sprintf("| %s | %s | %s | %.2f%% | %.2f%% to %.2f%% |\n",
						names[who], yes(s.atAirport, "airport", "booking"), yes(s.hard, "hard", "main"), 100*g.saving, 100*g.low, 100*g.high)
				} else {
					plain[same] = all
				}
				if !priced && r.low > 0 {
					if s.hard {
						hard[who]++
					} else {
						main[who]++
					}
				}
				if !priced && i == 0 {
					defer detail(w, names[who], all, r)
				}
			}
		}
	}
	_, _ = fmt.Fprintf(w, "\n%s\nThe goal of the parent ticket is a saving of at least 3%%.\n", verdict(main, hard))
	_, _ = fmt.Fprintf(w, "\n## Gain of the priced risk rule over the three hours rule\n\n| Traveller | Bags paid | Case | Gain | 95%% range |\n| --- | --- | --- | --- | --- |\n%s", gains)
}

// verdict applies the table that was fixed before the first score.
func verdict(main, hard [3]int) string {
	names := []string{"small bag", "cabin bag", "checked bag"}
	var holds, onlyMain []string
	for i, name := range names {
		switch {
		case main[i] == 2 && hard[i] == 2:
			holds = append(holds, name)
		case main[i] == 2:
			onlyMain = append(onlyMain, name)
		}
	}
	text := "STOP: no traveller surely saves money."
	switch {
	case main[1]+hard[1]+main[2]+hard[2] == 8:
		text = "GO ON: the saving holds with a cabin bag and with a checked bag."
	case len(holds) > 0:
		text = "NARROW: the saving holds only for: " + strings.Join(holds, ", ") + "."
	}
	if len(onlyMain) > 0 {
		text += " It holds in the main case but not in the hard case for: " + strings.Join(onlyMain, ", ") + "."
	}
	return text
}

// detail prints the splits of the main setting for one traveller.
func detail(w io.Writer, name string, all []outcome, r summary) {
	_, _ = fmt.Fprintf(w, "\n## %s, three hours, bags paid at booking, main case\n\n", name)
	_, _ = fmt.Fprintf(w, "Week by week: %s\nWith each week left out: %s\n", percents(r.weeks), percents(r.without))
	split := map[string][]outcome{}
	each, extra, offered := 0.0, 0, 0
	for _, o := range all {
		each += 1 - o.pick/o.single
		split[fmt.Sprintf("%2d days ahead", o.key.day-o.key.search)] = append(split[fmt.Sprintf("%2d days ahead", o.key.day-o.key.search)], o)
		direct := yes(o.nonstop, "best single ticket is nonstop", "best single ticket has a change")
		split[direct] = append(split[direct], o)
		if o.offered {
			offered++
			extra += o.extra
			split["offered: "+o.airlines] = append(split["offered: "+o.airlines], o)
		}
	}
	_, _ = fmt.Fprintf(w, "Plain average per case: %.2f%%. Offered trips are planned %.1f hours longer. Groups under 200 cases are not shown.\n\n", 100*each/float64(max(len(all), 1)), float64(extra)/60/float64(max(offered, 1)))
	for _, k := range slices.Sorted(maps.Keys(split)) {
		if len(split[k]) >= 200 {
			part := summarise(split[k])
			_, _ = fmt.Fprintf(w, "- %s: %d cases, %.2f%% (%.2f%% to %.2f%%)\n", k, len(split[k]), 100*part.saving, 100*part.low, 100*part.high)
		}
	}
}

func percents(all []float64) string {
	s := ""
	for i, x := range all {
		s += fmt.Sprintf("%s%.1f%%", yes(i > 0, ", ", ""), 100*x)
	}
	return s
}
