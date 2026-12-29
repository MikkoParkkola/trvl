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
}
