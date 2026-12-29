package roommatch

import (
	"fmt"
	"slices"
)

// maxField is the longest field, in bytes, that is trusted. A longer one is a
// page and not an offer.
const maxField = 4 << 10

// fact is what one offer promises about one thing.
type fact struct {
	words []string // sorted; none when the offer is silent
	// unclear is for what is mentioned and not understood: a denial or a hedge,
	// a choice, a second value, a word no list has. It is not silence.
	unclear bool
}

func (f *fact) add(word string) {
	if i, ok := slices.BinarySearch(f.words, word); !ok {
		f.words = slices.Insert(f.words, i, word)
	}
}

func (f fact) has(word string) bool { return slices.Contains(f.words, word) }

// settle finds a contradiction: two values where the fact can have one, or
// where the given word rules out any other.
func (f *fact) settle(alone string) {
	if len(f.words) > 1 && (alone == "" || f.has(alone)) {
		f.unclear = true
	}
}

// read takes a word at its value when the sentence promises it and is clear.
// A loose word that repeats what is known already does no harm.
func (f *fact) read(word string, m mood, clear bool) {
	switch {
	case m == plain && clear:
		f.add(word)
	case m != plain || !f.has(word):
		f.unclear = true
	}
}

type field int

const (
	inName field = iota
	inBed
	inText
)

// Room is an offer that has been read.
type Room struct {
	tooLong bool

	beds        choice
	bedsUnclear bool

	view, unit, bedrooms, bathroom, grade, access, smoking, guests fact

	promised, denied, named, foggy fact // features

	low, high float64 // square metres, 0 when silent
	sizeClash bool

	unread []string // words of the name that no fact covers, sorted
	name   []string // the name as facts and unread words, sorted
	proper bool     // the name holds a grade, a view or a word of the hotel's own
	all    string   // everything read, to tell two rooms of one seller apart
}

// Read reads an offer once, for any number of comparisons.
func Read(o Offer) Room {
	for _, s := range []string{o.Name, o.Bed, o.Text, o.Size} {
		if len(s) > maxField {
			return Room{tooLong: true}
		}
	}
	var r Room
	r.readField(o.Name, inName)
	r.setName()
	r.readField(o.Bed, inBed)
	r.readField(o.Text, inText)
	r.readField(o.Size, inText)

	for _, f := range []*fact{&r.bedrooms, &r.bathroom, &r.smoking, &r.guests} {
		f.settle("")
	}
	r.view.settle(noWindow)
	r.access.settle("no")
	for _, beds := range r.beds {
		for i := range beds {
			beds[i].assumed = false // "King" and "1 King Bed" are one promise now
		}
	}
	r.all = fmt.Sprint(r)
	return r
}

// setName keeps what the name alone says, before the other fields are read.
func (r *Room) setName() {
	if len(r.unit.words) > 1 { // "Suite Room" is a suite
		r.unit.words = slices.DeleteFunc(r.unit.words, func(s string) bool { return s == "room" })
	}
	for _, f := range []fact{r.view, r.unit, r.bedrooms, r.bathroom, r.grade, r.access, r.smoking, r.guests, r.named} {
		r.name = append(r.name, f.words...)
	}
	r.name = slices.DeleteFunc(r.name, func(s string) bool { return s == "room" })
	for _, beds := range r.beds {
		for _, b := range beds {
			r.name = append(r.name, fmt.Sprint(b.n, " ", b.kind))
		}
	}
	if r.high > 0 {
		r.name = append(r.name, fmt.Sprintf("%.1f to %.1f m2", r.low, r.high))
	}
	r.name = append(r.name, r.unread...)
	slices.Sort(r.name)
	slices.Sort(r.unread)
	r.proper = len(r.unread)+len(r.view.words)+len(r.grade.words) > 0
}

func (r *Room) readField(s string, where field) {
	var beds choice
	for _, line := range sentences(s) {
		setMoods(line, where)
		found, ok := readBeds(line, where)
		joined, fits := beds.refine(found)
		// Two sentences that both count beds may speak of two bedrooms.
		if !ok || !fits || len(joined) > maxSets || where == inText && beds.counted() && found.counted() {
			r.bedsUnclear = true
		} else {
			beds = joined
		}
		readSize(r, line, where)
		readViews(r, line, where)
		r.readWords(line, where)
		if where == inName {
			r.keepUnread(line)
		} else if where == inBed && slices.ContainsFunc(line, isLeft) {
			r.bedsUnclear = true
		}
	}
	joined, ok := r.beds.refine(beds)
	if !ok || len(joined) > maxSets {
		r.bedsUnclear = true
		return
	}
	r.beds = joined
}

// isLeft reports whether h says something that no fact was read from.
func isLeft(h hit) bool {
	return !h.used && !slices.Contains([]class{stop, filler, or, and, persons, onOffer}, h.class)
}

func has(line []hit, c class) bool {
	return slices.ContainsFunc(line, func(h hit) bool { return h.class == c })
}

// next is the class after line[i], or unknown at the end.
func next(line []hit, i int) class {
	if i+1 < len(line) {
		return line[i+1].class
	}
	return unknown
}

// roomFollows reports whether line[i] describes a room: "deluxe suite",
// "executive king room".
func roomFollows(line []hit, i int) bool {
	for i++; i < len(line) && (line[i].class == grade || line[i].class == bedKind); i++ {
	}
	return i < len(line) && (line[i].class == unit || line[i].class == chambre)
}

// readWords reads the facts that one phrase and its neighbours settle.
func (r *Room) readWords(line []hit, where field) {
	for i := range line {
		h := &line[i]
		if h.used {
			continue
		}
		describes := roomFollows(line, i)
		// In running text a single word may speak of anything.
		clear := where != inText || h.words > 1 || describes
		h.used = true
		switch {
		case h.class == unit && where == inName:
			r.unit.add(h.value)
			r.unit.unclear = r.unit.unclear || h.mood == foggy
		case h.class == chambre && where == inName:
			r.unit.add("room")
		case h.class == unit && h.value != "room":
			// A text may call the room a suite, or speak of another one.
			r.unit.read(h.value, plain, false)
		case h.class == number && h.n > 0 && (next(line, i) == bedroom || next(line, i) == chambre && where == inName):
			// "One bedroom has a king bed" may be one of several.
			r.bedrooms.read(fmt.Sprint(h.n, " bedrooms"), h.mood, where == inName || h.n > 1)
			line[i+1].used = true
		case h.class == number && where == inName && next(line, i) == persons:
			// "for 2 persons" may be the number searched for, and says nothing.
		case h.class == bathroom:
			r.bathroom.read(h.value+" bathroom", h.mood, true)
		case h.class == grade && where == inName:
			r.grade.add(h.value)
			r.grade.unclear = r.grade.unclear || h.mood == foggy
		case h.class == grade && (describes || i > 0 && line[i-1].class == roomTopic):
			r.grade.read(h.value, h.mood, len(r.grade.words) == 0)
		case h.class == access:
			if h.value != "no" && h.mood == plain && clear {
				r.access.add("yes")
			}
			if h.mood == denied && h.words > 1 {
				r.access.add("no")
			} else {
				r.access.read(h.value, h.mood, clear)
			}
		case h.class == smoking:
			r.smoking.read("smoking "+h.value, h.mood, clear || h.value == "no")
		case h.class == feature:
			r.readFeature(h, where, describes)
		case h.class == guests && h.mood == plain && (where == inName || describes):
			r.guests.add(h.value + " guests")
		case (h.class == atMost || h.class == upTo) && next(line, i) == number:
			if h.mood == plain && line[i+1].mood == plain && (h.class == atMost || next(line, i+1) == persons) {
				r.guests.add(fmt.Sprint(line[i+1].n, " guests"))
				line[i+1].used = true
			}
		default:
			h.used = false
		}
	}
}

func (r *Room) readFeature(h *hit, where field, describes bool) {
	if h.value == "corner" && where == inText && !describes {
		return // a text has quiet corners too
	}
	switch h.mood {
	case foggy:
		r.foggy.add(h.value)
	case denied:
		r.denied.add(h.value)
	default:
		r.promised.add(h.value)
	}
	if where == inName && h.mood != denied {
		r.named.add(h.value)
	}
}

// keepUnread notes every word of the name that no fact was read from.
func (r *Room) keepUnread(line []hit) {
	for i, h := range line {
		switch h.class {
		case stop, persons:
			continue
		case filler, or, and:
			// "Suite A" is not "Suite", though "a" is mostly an article.
			if len(h.word) > 1 || h.word == "|" || i+1 < len(line) && line[i+1].class != stop {
				continue
			}
		}
		if h.used {
			continue
		}
		if h.value != "" {
			r.unread = append(r.unread, h.value)
		} else {
			r.unread = append(r.unread, h.word)
		}
	}
}

const feetPerMetre = 10.7639 // square feet in a square metre

func readSize(r *Room, line []hit, where field) {
	outside := false // whether the last thing named has a size of its own
	for i := range line {
		h := &line[i]
		switch {
		case ownSize(*h):
			outside = true
		case h.class == unit || h.class == chambre:
			outside = false
		case h.class == stop && where != inText: // "with terrace, 30 m2"
			outside = false
		}
		if i == 0 || h.class != metres && h.class != feet || line[i-1].class != number {
			continue
		}
		switch next(line, i) { // "a 20 m2 room", "an 8 m2 balcony"
		case unit, chambre:
			outside = false
		case feature, outdoors:
			outside = ownSize(line[i+1])
		}
		if outside || h.mood != plain || line[i-1].mood != plain {
			continue // not this room's size; in a name it stays an unread word
		}
		low, high := line[i-1].size, line[i-1].size
		line[i-1].used, h.used = true, true
		if i >= 3 && line[i-3].class == number && (line[i-2].class == filler || line[i-2].class == upTo) && line[i-3].size > high/3 {
			low = line[i-3].size // "20 to 24 m2"
			line[i-3].used, line[i-2].used = true, true
		}
		if h.class == feet {
			low, high = low/feetPerMetre, high/feetPerMetre
		}
		if low <= 0 { // zero stands for "not given"
			continue
		}
		if r.high > 0 && sizesDiffer(r.low, r.high, low, high) {
			r.sizeClash = true
		}
		if r.high == 0 {
			r.low = low
		}
		r.low, r.high = min(r.low, low), max(r.high, high)
	}
}

func ownSize(h hit) bool {
	return h.class == outdoors || h.class == feature && slices.Contains([]string{"balcony", "terrace", "private pool"}, h.value)
}

// readViews ties each "view" to the places next to it.
func readViews(r *Room, line []hit, where field) {
	for i := range line {
		h := &line[i]
		switch h.class {
		case view:
			h.used = true
			value := h.value
			if value != noWindow {
				value += " view"
			}
			if i > 0 && line[i-1].class == partly {
				line[i-1].used = true
				value = "partial " + value
			}
			r.view.read(value, h.mood, true)
			r.view.unclear = r.view.unclear || partlyAfter(line, i)
		case viewWord:
			places, partial, clear := placesBefore(line, i)
			if len(places) == 0 || h.value == "overlooking" {
				places, clear = placesAfter(line, i)
			}
			if len(places) == 0 {
				// In a name, "Heron View" stays as two words of the hotel's own.
				r.view.unclear = r.view.unclear || where != inName || h.mood != plain
				continue
			}
			h.used = true
			for _, j := range places {
				line[j].used = true
				r.view.read(partial+line[j].value+" view", h.mood, clear)
			}
			r.view.unclear = r.view.unclear || !clear || partlyAfter(line, i)
		case place: // these say what the window shows without "view"
			if where == inName && (h.value == "courtyard" || h.value == "seafront" || h.value == "waterfront") {
				if next(line, i) != viewWord && !h.used {
					h.used = true
					r.view.add(h.value + " view")
				}
			}
		}
	}
}

// partlyAfter reports a qualifier behind the view, as in "sea view (partial)",
// that does not belong to a next view.
func partlyAfter(line []hit, i int) bool {
	if next(line, i) == stop {
		i++
	}
	return next(line, i) == partly && next(line, i+1) != place && next(line, i+1) != view
}

// placesBefore finds the places in "sea and garden view". It is not clear with
// a choice, or when the list goes on with a word it cannot read.
func placesBefore(line []hit, i int) (places []int, partial string, clear bool) {
	for j := i - 1; j >= 0; j-- {
		switch line[j].class {
		case place:
			places = append(places, j)
		case partly:
			line[j].used = true
			partial = "partial "
		case or, and:
			if len(places) == 0 || j == 0 || line[j-1].class != place {
				return places, partial, j == 0 || line[j-1].class != unknown
			}
			if line[j].class == or {
				return append(places, j-1), partial, false
			}
		default:
			return places, partial, true
		}
	}
	return places, partial, true
}

// placesAfter does the same for "view of the sea and the garden".
func placesAfter(line []hit, i int) (places []int, clear bool) {
	joined := false
	for j := i + 1; j < min(len(line), i+9); j++ {
		switch c := line[j].class; {
		case c == place:
			places, joined = append(places, j), false
		case c == filler:
		case c == or && len(places) == 0: // "o" is also an article
		case c == or && next(line, j) != place && next(line, j) != filler:
			return places, next(line, j) != unknown
		case c == or:
			return places, false
		case c == and && len(places) > 0:
			joined = true
		default:
			return places, c != unknown || !joined
		}
	}
	return places, true
}
