// Package roommatch decides whether two sellers' room offers at one hotel are
// the same room. docs/room-matching.md is the definition it follows; where it
// cannot read an offer it says NotSure.
package roommatch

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

// Room is an offer that has been read.
type Room struct{}

// Read reads an offer once, for any number of comparisons.
func Read(Offer) Room { return Room{} }

// Compare says whether a and b are the same room. Each list holds every room
// that seller offers at this hotel, a or b included; an empty list is unknown.
func Compare(a, b Room, listA, listB []Room) (Answer, Reason) { return NotSure, "" }
