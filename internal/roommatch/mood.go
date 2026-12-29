package roommatch

// mood says how a sentence speaks of a thing.
type mood int

const (
	plain  mood = iota
	denied      // "no balcony"
	foggy       // mentioned, and not clear whether it is promised
)

// setMoods marks what a sentence denies, and what it leaves open. It does not
// try to be a grammar: near a denial, what is not clearly inside or outside it
// is foggy, and a foggy fact is never the same as another.
func setMoods(line []hit, where field) {
	if has(line, hedge) {
		for i := range line {
			line[i].mood = foggy
		}
		return
	}
	now, clause := plain, 0
	for i := range line {
		h := &line[i]
		switch h.class {
		case stop:
			clause = i + 1
			if now != plain && where == inText {
				now = foggy // "no balcony, terrace or kitchen"
			} else {
				now = plain
			}
		case not:
			if h.value != "after" { // "a balcony is not included"
				for j := clause; j < i; j++ {
					line[j].mood = foggy
				}
			}
			now, clause = denied, i
			h.used = next(line, i) != unknown
		case and:
			if now == denied {
				now = foggy // "no balcony and a king bed"
			}
		}
		h.mood = now
	}
	for i := range line {
		if line[i].class == or && line[i].mood == plain {
			leaveOpen(line, i)
		}
	}
}

// leaveOpen handles the "or" at line[i]. With values of one fact on both
// sides, or a value on one side and a word it cannot read on the other, the
// offer promises neither. Choices of beds are read as such by readBeds.
func leaveOpen(line []hit, i int) {
	before, after := i-1, i+1
	if before >= 0 && line[before].class == filler {
		return // the Portuguese article in "vista para o mar"
	}
	counts := before >= 0 && line[before].class == number
	for after < len(line) && (line[after].class == filler || line[after].class == number) {
		if counts && line[after].class == number { // "1 or 2 beds"
			line[after].mood = foggy
			if after+1 < len(line) {
				line[after+1].mood = foggy
			}
			return
		}
		after++
	}
	if before < 0 || after == len(line) {
		return
	}
	a, b := factOf(line[before].class), factOf(line[after].class)
	switch {
	case a == bedKind && b == bedKind:
		return
	case a != unknown && a == b:
	case a != unknown && a != unit && line[after].class == unknown:
	case b != unknown && b != unit && line[before].class == unknown:
	default:
		return
	}
	for j := before; a != unknown && j >= 0 && factOf(line[j].class) == a; j-- {
		line[j].mood = foggy
	}
	for j := after; b != unknown && j < len(line) && factOf(line[j].class) == b; j++ {
		line[j].mood = foggy
	}
}

// factOf gives one class for all words of a fact, and unknown for the rest.
func factOf(c class) class {
	switch c {
	case bedKind, bedWord:
		return bedKind
	case view, viewWord, place, partly:
		return view
	case unit, chambre:
		return unit
	case bathroom, grade, access, smoking, feature:
		return c
	}
	return unknown
}
