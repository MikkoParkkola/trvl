package roommatch

import (
	"fmt"
	"slices"
)

// maxField is the longest field, in bytes, that is trusted. A longer one is a
// page and not an offer.
const maxField = 4 << 10

type state int

const (
	said  state = iota // the words say what is promised; no words, no promise
	open               // the seller says it is not guaranteed
	clash              // the offer contradicts itself, or cannot be read
)

// fact is what one offer promises about one thing.
type fact struct {
	words []string // sorted
	state state
}

func (f *fact) add(word string) {
	if i, ok := slices.BinarySearch(f.words, word); !ok {
		f.words = slices.Insert(f.words, i, word)
	}
}

func (f fact) has(word string) bool { return slices.Contains(f.words, word) }

// settle marks a contradiction: two values where the fact can have one, or
// where the given word rules out any other.
func (f *fact) settle(alone string) {
	if len(f.words) > 1 && (alone == "" || f.has(alone)) {
		f.state = clash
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

	beds     choice
	bedState state

	view, unit, bedrooms, bathroom, grade, access, smoking, guests fact

	unreadView bool // the text promises a view of something no word list has

	promised, denied, named fact // features

	low, high float64 // square metres, 0 when silent
	sizeClash bool

	unread []string // words of the name that no fact covers, sorted
	name   []string // the name as facts and unread words, sorted
	proper bool     // the name holds a grade, a view or a word of the hotel's own
	all    string   // everything read, to tell two rooms of one seller apart
}

// Read reads an offer once, for any number of comparisons.
func Read(o Offer) Room {
	var r Room
	for _, s := range []string{o.Name, o.Bed, o.Text, o.Size} {
		r.tooLong = r.tooLong || len(s) > maxField
	}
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
	r.name = append(r.name, r.unread...)
	slices.Sort(r.name)
	slices.Sort(r.unread)
	r.proper = len(r.unread)+len(r.view.words)+len(r.grade.words) > 0
}

func (r *Room) readField(s string, where field) {
	var beds choice
	for _, line := range sentences(s) {
		if where == inText && has(line, vague) {
			continue
		}
		if has(line, noPromise) {
			r.disclaim(line)
			if where == inName {
				r.keepUnread(line)
			}
			continue
		}
		found := readBeds(line, where)
		if joined, ok := beds.refine(found); ok {
			beds = joined
		} else { // two sentences, two bedrooms
			beds = beds.together(found)
		}
		readSize(r, line, where)
		readViews(r, line, where)
		r.readWords(line, where)
		if where == inName {
			r.keepUnread(line)
		} else if where == inBed && len(beds) == 0 && (has(line, unknown) || has(line, bedWord)) {
			r.bedState = clash
		}
	}
	joined, ok := r.beds.refine(beds)
	if !ok {
		r.bedState = clash
		return
	}
	r.beds = joined
}

func has(line []hit, c class) bool {
	return slices.ContainsFunc(line, func(h hit) bool { return h.class == c })
}

// disclaim takes back what the sentence calls not guaranteed.
func (r *Room) disclaim(line []hit) {
	for _, h := range line {
		switch h.class {
		case bedKind, bedWord, bedTopic:
			r.bedState = max(r.bedState, open)
		case viewWord, view:
			r.view.state = open
		case access:
			r.access.state = open
		case smoking:
			r.smoking.state = open
		}
	}
}

// denied reports a "no" or "without" shortly before line[i].
func denied(line []hit, i int) bool {
	for j := i - 1; j >= max(0, i-4) && line[j].class != stop; j-- {
		if line[j].class == not {
			line[j].used = true
			return true
		}
	}
	return false
}

// next is the class after line[i], or unknown at the end.
func next(line []hit, i int) class {
	if i+1 < len(line) {
		return line[i+1].class
	}
	return unknown
}

// readWords reads the facts that one phrase and its neighbours settle.
func (r *Room) readWords(line []hit, where field) {
	for i := range line {
		h := &line[i]
		if h.used || where == inBed && h.class != atMost {
			continue
		}
		roomFollows := next(line, i) == unit || next(line, i) == chambre
		// In running text a single word may speak of anything.
		clear := where == inName || h.words > 1 || roomFollows
		h.used = true
		switch {
		case h.class == unit && where == inName:
			r.unit.add(h.value)
		case h.class == chambre && where == inName:
			r.unit.add("room")
		case h.class == unit && h.value != "room" && speaksOfThis(line, i):
			r.readUnitInText(h.value)
		case h.class == number && h.n == 1 && next(line, i) == bedroom && where == inText:
			// "One bedroom has a king bed" may be one of several.
		case h.class == number && h.n > 0 && (next(line, i) == bedroom || next(line, i) == chambre && where == inName):
			r.bedrooms.add(fmt.Sprint(h.n, " bedrooms"))
			line[i+1].used = true
		case h.class == number && where == inName && next(line, i) == persons:
			// "for 2 persons" may be the number searched for, and says nothing.
		case h.class == bathroom:
			r.bathroom.add(h.value + " bathroom")
		case h.class == grade && where == inName:
			r.grade.add(h.value)
		case h.class == grade && roomFollows && len(r.grade.words) == 0:
			r.grade.add(h.value)
		case h.class == access && clear:
			if h.value != "no" && denied(line, i) {
				r.access.add("no")
				break
			}
			if h.value != "no" {
				r.access.add("yes")
			}
			r.access.add(h.value)
		case h.class == smoking && (clear || h.value == "no"):
			r.smoking.add("smoking " + h.value)
		case h.class == feature:
			r.readFeature(h.value, where, denied(line, i), clear)
		case h.class == guests && (where == inName || roomFollows):
			r.guests.add(h.value + " guests")
		case (h.class == atMost || h.class == upTo) && next(line, i) == number:
			if h.class == atMost || next(line, i+1) == persons {
				r.guests.add(fmt.Sprint(line[i+1].n, " guests"))
				line[i+1].used = true
			}
		default:
			h.used = false
		}
	}
}

// speaksOfThis reports whether "this" stands shortly before line[i].
func speaksOfThis(line []hit, i int) bool {
	for j := i - 1; j >= max(0, i-3) && line[j].class != stop; j-- {
		if line[j].class == this {
			return true
		}
	}
	return false
}

func (r *Room) readUnitInText(kind string) {
	switch {
	case len(r.unit.words) == 0:
		r.unit.add(kind)
	case !r.unit.has(kind) && !r.unit.has("studio"): // a studio may be called an apartment or a suite
		r.unit.state = clash
	}
}

func (r *Room) readFeature(name string, where field, denied, clear bool) {
	switch {
	case denied:
		r.denied.add(name)
	case where == inName:
		r.named.add(name)
		r.promised.add(name)
	case name != "corner" || clear: // a text has quiet corners too
		r.promised.add(name)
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
	outside := slices.ContainsFunc(line, func(h hit) bool {
		return h.class == outdoors || h.class == feature
	})
	for i := range line {
		h := &line[i]
		if i == 0 || h.class != metres && h.class != feet || line[i-1].class != number {
			continue
		}
		from := i - 1
		if i >= 3 && line[i-3].class == number && (line[i-2].class == filler || line[i-2].class == upTo) {
			from = i - 3 // "20 to 24 m2"
		}
		low, high := line[from].size, line[i-1].size
		for j := from; j <= i; j++ {
			line[j].used = true
		}
		if h.class == feet {
			low, high = low/feetPerMetre, high/feetPerMetre
		}
		if low < 4 || where == inText && outside { // zero stands for "not given"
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

// readViews ties each "view" to the places next to it.
func readViews(r *Room, line []hit, where field) {
	add := func(places []int, partial string) {
		for _, i := range places {
			r.view.add(partial + line[i].value + " view")
			line[i].used = true
		}
	}
	for i := range line {
		h := &line[i]
		switch {
		case h.class == view:
			h.used = true
			if h.value == noWindow {
				r.view.add(noWindow)
			} else if !denied(line, i) {
				r.view.add(h.value + " view")
			}
		case h.class == viewWord:
			places, partial := placesBefore(line, i)
			if len(places) == 0 || h.value == "overlooking" {
				places = placesAfter(line, i, where)
			}
			if denied(line, i) {
				continue
			}
			if len(places) == 0 {
				r.unreadView = r.unreadView || where == inText
				continue
			}
			h.used = true
			add(places, partial)
		}
	}
	if where != inName {
		return
	}
	for i, h := range line { // these say what the window shows without "view"
		if h.class == place && !h.used && slices.Contains([]string{"courtyard", "seafront", "waterfront"}, h.value) {
			add([]int{i}, "")
		}
	}
}

func placesBefore(line []hit, i int) (places []int, partial string) {
	for j := i - 1; j >= 0; j-- {
		switch line[j].class {
		case place:
			places = append(places, j)
		case partly:
			line[j].used = true
			partial = "partial "
		case or, and:
			if len(places) == 0 || j == 0 || line[j-1].class != place {
				return places, partial
			}
		default:
			return places, partial
		}
	}
	return places, partial
}

func placesAfter(line []hit, i int, where field) (places []int) {
	for j := i + 1; j < min(len(line), i+7); j++ {
		switch c := line[j].class; {
		case c == place:
			places = append(places, j)
		case c == filler, c == or, c == and && len(places) > 0: // "o" is also an article
		case c == unknown && where == inText && len(places) == 0: // "views of the old city"
		default:
			return places
		}
	}
	return places
}
