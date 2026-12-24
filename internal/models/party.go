package models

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
