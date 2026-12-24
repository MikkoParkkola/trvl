package hotels

import "testing"

// MIK-11564: guests is the whole party. Trivago gets the adults, the children
// with their ages, and the real number of rooms.
func TestTrivagoAccommodationArgsSplitTheParty(t *testing.T) {
	got := trivagoAccommodationArgs("Vienna", HotelSearchOptions{
		CheckIn: "2027-04-10", CheckOut: "2027-04-12", Guests: 4, ChildrenAges: []int{7, 10}, Rooms: 2,
	}, "eur")
	if got["adults"] != 2 || got["children"] != 2 || got["children_ages"] != "7-10" || got["rooms"] != 2 {
		t.Errorf("args = %v, want 2 adults, 2 children aged 7-10, 2 rooms", got)
	}
	if got["currency"] != "EUR" {
		t.Errorf("currency = %v, want EUR", got["currency"])
	}
}

func TestTrivagoAccommodationArgsWithoutAgesStayAsBefore(t *testing.T) {
	got := trivagoAccommodationArgs("Vienna", HotelSearchOptions{CheckIn: "2027-04-10", CheckOut: "2027-04-12", Guests: 3}, "EUR")
	if got["adults"] != 3 || got["rooms"] != 1 {
		t.Errorf("args = %v, want 3 adults in 1 room", got)
	}
	if _, ok := got["children"]; ok {
		t.Errorf("no ages must send no children: %v", got)
	}
}
