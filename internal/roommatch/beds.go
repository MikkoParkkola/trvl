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

// maxSets is the most sets of beds one offer may leave open. No seller lists
// more, and it bounds the work on a hostile text.
const maxSets = 8

// readBeds reads the beds that one sentence promises. It fails when the
// sentence speaks of a bed and does not make clear which.
func readBeds(line []hit, where field) (choice, bool) {
	nouns := bedNouns(line)
	var out choice
	clear, lastOr := true, -1
	for i := range line {
		h := &line[i]
		switch h.class {
		case or, filler:
			// "Of" is Dutch for "or" when it comes straight after a bed.
			if h.class == or || h.word == "of" && i > 0 && factOf(line[i-1].class) == bedKind {
				lastOr = i
			}
			continue
		case oddBed:
			if where != inName && (h.value != "extra" || !has(line, onOffer) && !has(line, hedge)) {
				clear = false
			}
			continue
		case bedWord, bedTopic:
			// "A comfortable bed" says nothing, "two beds" says too little.
			counted := i > 0 && line[i-1].class == number && !h.used && next(line, i) != bedKind
			if where == inText && (h.mood != plain || counted) {
				clear = false
			}
			continue
		case bedKind:
		default:
			continue
		}
		kind, _, _ := strings.Cut(h.value, " ")
		if sizeOfSofa(line, i, nouns) {
			h.used = true
			continue
		}
		if where == inText && nouns[i] == "" && (kind == "double" || next(line, i) != unit) {
			// "This double room" speaks of guests; "a king bed or queen" of a bed.
			clear = clear && (lastOr < 1 || lastOr != i-1 || factOf(line[i-2].class) != bedKind || next(line, i) == unit)
			continue
		}
		if h.mood != plain {
			clear = false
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
		if i > 0 && (line[i-1].class == bedWord || kind == "sofa" && sizeOfSofa(line, i-1, nouns)) {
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
			if len(out) == maxSets {
				return nil, false
			}
			out = append(out, nil)
			lastOr = -1
		}
		beds, ok := addBed(out[len(out)-1], b)
		out[len(out)-1], clear = beds, clear && ok
	}
	return out.settle(), clear
}

// sizeOfSofa reports whether line[i] is the size of the sofa bed beside it, as
// in "king size sofa bed", and no bed of its own.
func sizeOfSofa(line []hit, i int, nouns []string) bool {
	sofa := func(j int) bool {
		return j >= 0 && j < len(line) && line[j].class == bedKind && line[j].value == "sofa bed"
	}
	return line[i].class == bedKind && nouns[i] == "" && (sofa(i-1) || sofa(i+1))
}

// bedNouns says for each kind of bed whether the offer calls it a "bed" or
// "beds", before it, after it or, as in "a king and a queen bed", after the next.
func bedNouns(line []hit) []string {
	nouns := make([]string, len(line))
	noun := func(plural bool) string {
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
			nouns[i] = noun(own == "beds" || line[i].plural)
		case next(line, i) == bedWord:
			nouns[i] = noun(line[i+1].value == "beds" || line[i+1].plural)
		case i > 0 && line[i-1].class == bedWord:
			nouns[i] = noun(line[i-1].value == "beds" || line[i-1].plural)
		case i > 0 && line[i-1].class == bedTopic, i > 1 && line[i-1].class == number && line[i-2].class == bedWord:
			nouns[i] = "bed" // "bed type: king", "beds: 1 king"
		case next(line, i) == or || next(line, i) == and:
			for j := i + 2; j < min(len(line), i+4); j++ {
				if nouns[j] != "" {
					nouns[i] = "bed"
				}
			}
		}
	}
	return nouns
}

// addBed adds b to one set of beds. "Queen room with two queen beds" has two;
// "1 king bed and 1 king bed" may have one or two, and fails.
func addBed(beds []bed, b bed) ([]bed, bool) {
	for i, old := range beds {
		if old.kind == b.kind {
			both, ok := sameBed(old, b)
			beds[i] = both
			return beds, ok && (old.assumed || b.assumed)
		}
	}
	return append(beds, b), true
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
	for _, beds := range c {
		// Sellers call a queen bed "grand lit", and also any other double bed.
		if i := slices.IndexFunc(beds, func(b bed) bool { return b.kind == "grand-lit" }); i >= 0 {
			queen := slices.Clone(beds)
			queen[i].kind, beds[i].kind = "queen", "double"
			slices.SortFunc(queen, compareBeds)
			out = append(out, queen)
		}
		slices.SortFunc(beds, compareBeds)
		out = append(out, beds)
	}
	for i, beds := range out { // a "grand lit" beside a queen bed may make two
		for j := len(beds) - 1; j > 0; j-- {
			if beds[j].kind == beds[j-1].kind {
				beds = slices.Delete(beds, j, j+1)
				beds[j-1].n = 0
			}
		}
		out[i] = beds
	}
	slices.SortFunc(out, func(a, b []bed) int { return slices.CompareFunc(a, b, compareBeds) })
	return slices.CompactFunc(out, func(a, b []bed) bool { return slices.CompareFunc(a, b, compareBeds) == 0 })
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
		matched++
	}
	return joined, matched == min(len(x), len(y))
}

// counted reports whether the offer itself gives a number of beds.
func (c choice) counted() bool {
	return slices.ContainsFunc(c, func(beds []bed) bool {
		return slices.ContainsFunc(beds, func(b bed) bool { return !b.assumed })
	})
}

// compareChoices compares two known choices of beds.
func compareChoices(a, b choice) verdict {
	worst := max(worstMatch(a, b), worstMatch(b, a))
	if worst < differ && len(a) == len(b) {
		return worst
	}
	for _, x := range a {
		for _, y := range b {
			if compareSets(x, y) != differ {
				return unsure
			}
		}
	}
	return differ
}

// worstMatch finds the set in a that b has the least equal for.
func worstMatch(a, b choice) verdict {
	worst := agree
	for _, x := range a {
		best := differ
		for _, y := range b {
			best = min(best, compareSets(x, y))
		}
		worst = max(worst, best)
	}
	return worst
}

func compareSets(x, y []bed) verdict {
	x, sofaX := splitSofa(x)
	y, sofaY := splitSofa(y)
	if len(x) > len(y) {
		x, y = y, x
	}
	out := agree
	if len(sofaX) != len(sofaY) {
		out = oneSided
	} else if !slices.Equal(sofaX, sofaY) {
		out = unsure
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
	case len(x) == 0, slices.ContainsFunc(y, func(b bed) bool { return b.n == 0 }):
		return unsure // only a sofa bed; or "double queen", which may be two queens
	}
	return differ // the number of beds counts: one king is not a king and two twins
}

// splitSofa takes the sofa bed out of a set.
func splitSofa(beds []bed) (others, sofa []bed) {
	for _, b := range beds {
		if b.kind == "sofa" {
			sofa = append(sofa, b)
		} else {
			others = append(others, b)
		}
	}
	return others, sofa
}
