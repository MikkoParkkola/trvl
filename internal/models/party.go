package models

import (
	"fmt"
	"strconv"
	"strings"
)

// Party is the group a hotel price or room reply was priced for. It is named
// in the reply so the traveller sees how many people the price covers.
type Party struct {
	Adults       int   `json:"adults"`
	ChildrenAges []int `json:"children_ages,omitempty"`
	Rooms        int   `json:"rooms"`
}

// NewParty builds the Party for a request: guests is the whole party as in
// PartyOf, and rooms below one means one room.
func NewParty(guests int, childrenAges []int, rooms int) Party {
	adults, _ := PartyOf(guests, childrenAges)
	if rooms < 1 {
		rooms = 1
	}
	return Party{Adults: adults, ChildrenAges: append([]int(nil), childrenAges...), Rooms: rooms}
}

// String names the party in one plain line, e.g.
// "2 adults, 2 children (ages 7, 10), 1 room".
func (p Party) String() string {
	plural := func(n int, one, many string) string {
		if n == 1 {
			return fmt.Sprintf("%d %s", n, one)
		}
		return fmt.Sprintf("%d %s", n, many)
	}
	parts := []string{plural(p.Adults, "adult", "adults")}
	if len(p.ChildrenAges) > 0 {
		ages := make([]string, len(p.ChildrenAges))
		for i, a := range p.ChildrenAges {
			ages[i] = strconv.Itoa(a)
		}
		parts = append(parts, plural(len(p.ChildrenAges), "child", "children")+" (ages "+strings.Join(ages, ", ")+")")
	}
	parts = append(parts, plural(max(p.Rooms, 1), "room", "rooms"))
	return strings.Join(parts, ", ")
}

// PartyOf turns a hotel request into the adults and children a source is
// asked to price. guests is the whole party (adults plus children, as
// search_accommodations defines it) and childrenAges lists one age per child.
//
// The children are exactly the ages given. The adults are the rest of the
// party, never fewer than one: a party with as many ages as guests (or more)
// still has an adult, because a child cannot book a room alone. guests <= 0
// means the default of 2 adults.
func PartyOf(guests int, childrenAges []int) (adults, children int) {
	children = len(childrenAges)
	if guests <= 0 {
		return 2, children
	}
	adults = guests - children
	if adults < 1 {
		adults = 1
	}
	return adults, children
}
