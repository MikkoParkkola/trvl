package roommatch

import (
	"cmp"
	"slices"
	"strings"
)

// bed is a kind of bed and how many of them.
type bed struct {
	kind    string
	n       int  // 0 when the seller does not say
	assumed bool // n is what the word stands for, and gives way to a number
}

// choice is the sets of beds the guest may get; one of them will be there.
type choice [][]bed

// readBeds reads the beds that one sentence promises.
func readBeds(line []hit, where field) choice {
	nouns := bedNouns(line)
	var out choice
	lastOr := -1
	for i := range line {
		h := &line[i]
		// "Of" is Dutch for "or" when it comes straight after a bed.
		if h.class == or || h.word == "of" && i > 0 && (line[i-1].class == bedKind || line[i-1].class == bedWord) {
			lastOr = i
		}
		if h.class != bedKind {
			continue
		}
		kind, _, _ := strings.Cut(h.value, " ")
		if where == inText && nouns[i] == "" && (kind != "twin" || next(line, i) != unit) {
			continue // "this double room" speaks of guests
		}
		if denied(line, i) {
			continue
		}
		b := bed{kind: kind, n: 1, assumed: true}
		switch {
		case kind == "twin" && nouns[i] != "bed":
			b.n = 2 // two singles
		case nouns[i] == "beds", nouns[i] == "" && (kind == "double" || h.plural):
			b.n = 0
		}
		h.used = true
		first := i
		if i > 0 && line[i-1].class == bedWord {
			first--
			line[first].used = true
		}
		if i+1 < len(line) && line[i+1].class == bedWord {
			line[i+1].used = true
		}
		if first > 0 && line[first-1].class == number && line[first-1].n > 0 {
			b.n, b.assumed = line[first-1].n, false
			line[first-1].used = true
		}
		if len(out) == 0 || lastOr >= max(0, i-4) {
			out = append(out, nil)
			lastOr = -1
		}
		out[len(out)-1] = addBed(out[len(out)-1], b)
	}
	return out.settle()
}

// bedNouns says for each kind of bed whether the offer calls it a "bed" or
// "beds", before it, after it or, as in "king or queen bed", after the next one.
func bedNouns(line []hit) []string {
	nouns := make([]string, len(line))
	number := func(plural bool) string {
		if plural {
			return "beds"
		}
		return "bed"
	}
	for i := len(line) - 1; i >= 0; i-- {
		if line[i].class != bedKind {
			continue
		}
		_, own, _ := strings.Cut(line[i].value, " ")
		switch {
		case own != "":
			nouns[i] = number(own == "beds" || line[i].plural)
		case next(line, i) == bedWord:
			nouns[i] = number(line[i+1].value == "beds" || line[i+1].plural)
		case i > 0 && line[i-1].class == bedWord:
			nouns[i] = number(line[i-1].value == "beds" || line[i-1].plural)
		case next(line, i) == or:
			for j := i + 2; j < min(len(line), i+4); j++ {
				if nouns[j] != "" {
					nouns[i] = "bed"
				}
			}
		}
	}
	return nouns
}

// addBed adds b to one set of beds. "Queen room with two queen beds" has two.
func addBed(beds []bed, b bed) []bed {
	for i, old := range beds {
		if old.kind != b.kind {
			continue
		}
		if both, ok := sameBed(old, b); ok {
			beds[i] = both
		} else {
			beds[i].n = 0
		}
		return beds
	}
	return append(beds, b)
}

// sameBed joins two mentions of one kind if the numbers allow it.
func sameBed(a, b bed) (bed, bool) {
	if a.n == 0 || a.assumed && b.n != 0 {
		a, b = b, a
	}
	return a, a.n == b.n || b.n == 0 || b.assumed
}

// settle writes a choice in one way only, whatever words it came from.
func (c choice) settle() choice {
	var out choice
	sofa := bed{kind: "sofa"}
	hasSofa := false
	for _, beds := range c {
		main := slices.DeleteFunc(slices.Clone(beds), func(b bed) bool { return b.kind == sofa.kind })
		alone := len(main) < len(beds)
		hasSofa = hasSofa || alone && len(main) == 0
		if len(main) == 0 {
			continue
		}
		// Sellers call a queen bed "grand lit", and also any other double bed.
		if i := slices.IndexFunc(main, func(b bed) bool { return b.kind == "grand-lit" }); i >= 0 {
			queen := slices.Clone(main)
			queen[i].kind, main[i].kind = "queen", "double"
			out = append(out, withSofa(queen, alone))
		}
		out = append(out, withSofa(main, alone))
	}
	if hasSofa { // "3 king beds | 1 sofa bed" has the sofa bed beside the others
		if len(out) == 0 {
			return choice{{sofa}}
		}
		for i := range out {
			if out[i][len(out[i])-1].kind != sofa.kind {
				out[i] = append(out[i], sofa)
			}
		}
	}
	slices.SortFunc(out, func(a, b []bed) int { return slices.CompareFunc(a, b, compareBeds) })
	return slices.CompactFunc(out, func(a, b []bed) bool { return slices.CompareFunc(a, b, compareBeds) == 0 })
}

// withSofa sorts a set of beds and puts the sofa bed last.
func withSofa(beds []bed, sofa bool) []bed {
	slices.SortFunc(beds, compareBeds)
	if sofa {
		beds = append(beds, bed{kind: "sofa"})
	}
	return beds
}

func compareBeds(a, b bed) int {
	return cmp.Or(strings.Compare(a.kind, b.kind), cmp.Compare(a.n, b.n))
}

// refine reads two statements about one room as one: "king or twin beds" and
// "1 king bed" is a king bed. It fails when they cannot both be true.
func (c choice) refine(d choice) (choice, bool) {
	if len(c) == 0 || len(d) == 0 {
		return append(c, d...), true
	}
	var out choice
	for _, x := range c {
		for _, y := range d {
			if beds, ok := joinSets(x, y); ok {
				out = append(out, beds)
			}
		}
	}
	return out.settle(), len(out) > 0
}

// joinSets succeeds when one set says no more than the other already does.
func joinSets(x, y []bed) ([]bed, bool) {
	joined, matched := slices.Clone(x), 0
	for _, b := range y {
		i := slices.IndexFunc(joined, func(a bed) bool { return a.kind == b.kind })
		if i < 0 {
			joined = append(joined, b)
			continue
		}
		both, ok := sameBed(joined[i], b)
		if !ok {
			return nil, false
		}
		joined[i] = both
		if b.kind != "sofa" {
			matched++
		}
	}
	return joined, matched == min(mainBeds(x), mainBeds(y))
}

func mainBeds(beds []bed) int {
	if n := len(beds); n > 0 && beds[n-1].kind == "sofa" {
		return n - 1
	}
	return len(beds)
}

// together puts the beds of two bedrooms into one offer.
func (c choice) together(d choice) choice {
	var out choice
	for _, x := range c {
		for _, y := range d {
			beds := slices.Clone(x)
			for _, b := range y {
				beds = addBed(beds, b)
			}
			out = append(out, beds)
		}
	}
	return out.settle()
}

// compareChoices compares what two offers promise about the bed.
func compareChoices(a, b choice) verdict {
	if len(a) == 0 && len(b) == 0 {
		return silent
	}
	if len(a) == 0 || len(b) == 0 {
		return oneSided
	}
	worst, possible := agree, false
	for _, x := range a {
		best := differ
		for _, y := range b {
			best = min(best, compareSets(x, y))
		}
		possible = possible || best != differ
		worst = max(worst, best)
	}
	switch {
	case !possible:
		return differ
	case len(a) != len(b) || worst == differ:
		return unsure
	}
	return worst
}

func compareSets(x, y []bed) verdict {
	sofaX, sofaY := mainBeds(x) < len(x), mainBeds(y) < len(y)
	x, y = x[:mainBeds(x)], y[:mainBeds(y)]
	if len(x) > len(y) {
		x, y = y, x
	}
	out := agree
	if sofaX != sofaY {
		out = oneSided
	}
	for _, a := range x {
		i := slices.IndexFunc(y, func(b bed) bool { return b.kind == a.kind })
		switch {
		case i < 0, a.n != y[i].n && a.n > 0 && y[i].n > 0:
			return differ
		case a.n != y[i].n:
			out = unsure
		}
	}
	switch {
	case len(x) == len(y):
		return out
	case len(x) == 0:
		return oneSided
	case slices.ContainsFunc(y, func(b bed) bool { return b.n == 0 }):
		return unsure // "double queen" may be two queens
	}
	return differ // the number of beds counts: one king is not a king and two twins
}
