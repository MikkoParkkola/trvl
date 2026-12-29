// Package roommatch decides whether two sellers' room offers at one hotel are
// the same room. docs/room-matching.md is the definition it follows; where it
// cannot read an offer it says NotSure.
package roommatch

import "slices"

// Offer is one room as the seller wrote it. Size carries its unit.
type Offer struct{ Name, Bed, Text, Size string }

// Answer is what Compare says about two offers.
type Answer string

// The answers, spelled the way scripts/roomscore reads them.
const (
	Same      Answer = "same"
	Different Answer = "different"
	NotSure   Answer = "unsure"
)

// Reason names the fact or rule that settled an answer.
type Reason string

const (
	byBed     Reason = "bed"
	byUnit    Reason = "unit"
	byView    Reason = "view"
	byGrade   Reason = "grade"
	byAccess  Reason = "accessibility"
	bySmoking Reason = "smoking"
	byFeature Reason = "feature"
	bySize    Reason = "size"
	byGuests  Reason = "guests"
	byWords   Reason = "unread words"
	byNothing Reason = "nothing to stand on"
	byLength  Reason = "too long"
	byName    Reason = "one name"
	byPromise Reason = "same promise"
)

// verdict is what two offers say about one fact, from best to worst.
type verdict int

const (
	silent   verdict = iota // neither promises anything
	agree                   // both promise the same
	oneSided                // only one promises it, or promises more
	unsure                  // one of them is not understood, or leaves it open
	differ                  // no room can keep both promises
)

// Compare says whether a and b are the same room. Each list holds every room
// that seller offers at this hotel, a or b included; an empty list is unknown.
func Compare(a, b Room, listA, listB []Room) (Answer, Reason) {
	if a.tooLong || b.tooLong {
		return NotSure, byLength
	}
	oneName := isOneName(a, b, listA, listB)
	soldApart := func(get func(Room) fact) bool {
		return sellsBoth(listA, a, b, get) || sellsBoth(listB, b, a, get)
	}
	bed, view, grade := compareBedding(a, b), compareView(a, b, soldApart), compareGrade(a, b, soldApart)

	facts := []struct {
		reason  Reason
		verdict verdict
		byName  bool // one name settles what only one side promises
	}{
		{byBed, bed, true},
		{byUnit, compareUnit(a, b), false},
		{byUnit, compareWords(a.bedrooms, b.bedrooms, differ), false},
		{byUnit, compareWords(a.bathroom, b.bathroom, differ), true},
		{byView, view, true},
		{byGrade, grade, false},
		{byAccess, compareAccess(a, b), false},
		{bySmoking, compareWords(a.smoking, b.smoking, differ), false},
		{byFeature, compareFeatures(a, b), false},
	}
	for _, f := range facts {
		if f.verdict == differ {
			return Different, f.reason
		}
	}
	if !a.sizeClash && !b.sizeClash && a.high > 0 && b.high > 0 && sizesDiffer(a.low, a.high, b.low, b.high) {
		return Different, bySize
	}
	if compareWords(a.guests, b.guests, differ) == differ {
		return Different, byGuests
	}
	for _, f := range facts {
		if f.verdict == unsure || f.verdict == oneSided && (!oneName || !f.byName) {
			return NotSure, f.reason
		}
	}
	switch {
	case !slices.Equal(a.unread, b.unread):
		return NotSure, byWords
	case oneName:
		return Same, byName
	case bed == agree || view == agree || grade == agree:
		return Same, byPromise
	}
	return NotSure, byNothing
}

// isOneName applies the one-name rule: the hotel calls one room by this name,
// as far as both lists show.
func isOneName(a, b Room, listA, listB []Room) bool {
	return a.proper && slices.Equal(a.name, b.name) &&
		len(listA) > 0 && len(listB) > 0 && !nameIsShared(a, listA) && !nameIsShared(b, listB)
}

// nameIsShared reports whether another room has all the words of r's name.
func nameIsShared(r Room, list []Room) bool {
	return slices.ContainsFunc(list, func(other Room) bool {
		return other.tooLong || other.all != r.all && holdsAll(other.name, r.name)
	})
}

// holdsAll reports whether the sorted list all holds every word of the sorted
// list some, repeats included.
func holdsAll(all, some []string) bool {
	for _, word := range all {
		if len(some) > 0 && some[0] == word {
			some = some[1:]
		}
	}
	return len(some) == 0
}

// sellsBoth reports whether the seller of mine also sells a room that differs
// from it as theirs does: the other word, with this bed and kind of unit. A
// listing that is silent on a bed or unit that one of the two states proves
// nothing about it.
func sellsBoth(list []Room, mine, theirs Room, get func(Room) fact) bool {
	return slices.ContainsFunc(list, func(r Room) bool {
		if len(r.beds) == 0 && len(theirs.beds) > 0 || len(r.unit.words) == 0 && len(mine.unit.words)+len(theirs.unit.words) > 0 {
			return false
		}
		return !get(r).unclear && slices.Equal(get(r).words, get(theirs).words) &&
			compareUnit(r, mine) <= agree &&
			compareBedding(r, mine) <= agree && compareBedding(r, theirs) != differ
	})
}

// compareWords compares two facts; other is the verdict on different words.
func compareWords(a, b fact, other verdict) verdict {
	switch {
	case a.unclear || b.unclear:
		return unsure
	case len(a.words) == 0 && len(b.words) == 0:
		return silent
	case len(a.words) == 0 || len(b.words) == 0:
		return oneSided
	case slices.Equal(a.words, b.words):
		return agree
	}
	return other
}

func compareBedding(a, b Room) verdict {
	switch {
	case a.bedsUnclear || b.bedsUnclear:
		return unsure
	case len(a.beds) == 0 && len(b.beds) == 0:
		return silent
	case len(a.beds) == 0 || len(b.beds) == 0:
		return oneSided
	}
	return compareChoices(a.beds, b.beds)
}

func compareUnit(a, b Room) verdict {
	v := compareWords(a.unit, b.unit, differ)
	room := func(f fact) bool { return len(f.words) == 0 || slices.Equal(f.words, []string{"room"}) }
	switch {
	case v == oneSided && room(a.unit) && room(b.unit):
		return silent // a name without a kind of unit is mostly a room's
	case v == differ && slices.ContainsFunc(a.unit.words, b.unit.has):
		return unsure // "studio" and "studio suite"
	}
	return v
}

func compareView(a, b Room, soldApart func(func(Room) fact) bool) verdict {
	v := compareWords(a.view, b.view, differ)
	if v != differ || a.view.has(noWindow) || b.view.has(noWindow) {
		return v
	}
	apart := soldApart(func(r Room) fact { return r.view })
	if holdsAll(a.view.words, b.view.words) || holdsAll(b.view.words, a.view.words) {
		if apart {
			return unsure // one name does not settle what a seller tells apart
		}
		return oneSided
	}
	if apart && !slices.ContainsFunc(a.view.words, b.view.has) {
		return differ
	}
	return unsure
}

func compareGrade(a, b Room, soldApart func(func(Room) fact) bool) verdict {
	v := compareWords(a.grade, b.grade, differ)
	if v == differ && !soldApart(func(r Room) fact { return r.grade }) {
		return unsure
	}
	return v
}

func compareAccess(a, b Room) verdict {
	v := compareWords(a.access, b.access, unsure)
	if v == unsure && !a.access.unclear && !b.access.unclear && a.access.has("no") != b.access.has("no") {
		return differ
	}
	return v
}

// compareFeatures looks at a feature only when one side has it in the name or
// says the room is without it.
func compareFeatures(a, b Room) verdict {
	out := silent
	for _, side := range [][2]Room{{a, b}, {b, a}} {
		mine, theirs := side[0], side[1]
		for _, f := range append(slices.Clone(mine.named.words), mine.denied.words...) {
			unclear := func(r Room) bool { return r.foggy.has(f) || r.promised.has(f) && r.denied.has(f) }
			switch {
			case unclear(mine) || unclear(theirs):
				out = max(out, unsure)
			case mine.denied.has(f) && theirs.promised.has(f), mine.named.has(f) && theirs.denied.has(f):
				return differ
			case mine.named.has(f) && !theirs.promised.has(f):
				out = max(out, oneSided)
			}
		}
	}
	return out
}

// sizesDiffer compares the closest sizes of two ranges: they differ when the
// gap is more than a tenth of the larger one.
func sizesDiffer(lowA, highA, lowB, highB float64) bool {
	larger, smaller := max(lowA, lowB), min(highA, highB)
	return larger-smaller > larger/10+1e-9
}
