package models

import "testing"

func TestPartyIsNamedInOnePlainLine(t *testing.T) {
	cases := []struct {
		party Party
		want  string
	}{
		{NewParty(0, nil, 0), "2 adults, 1 room"},
		{NewParty(1, nil, 1), "1 adult, 1 room"},
		{NewParty(4, []int{7, 10}, 2), "2 adults, 2 children (ages 7, 10), 2 rooms"},
		{NewParty(2, []int{7, 10}, 1), "1 adult, 2 children (ages 7, 10), 1 room"},
	}
	for _, c := range cases {
		if got := c.party.String(); got != c.want {
			t.Errorf("party %+v reads %q, want %q", c.party, got, c.want)
		}
	}
}

func TestPartyOf(t *testing.T) {
	cases := []struct {
		name         string
		guests       int
		ages         []int
		adults, kids int
	}{
		{"no ages, two guests", 2, nil, 2, 0},
		{"no ages, three guests", 3, nil, 3, 0},
		{"four guests, two children", 4, []int{7, 10}, 2, 2},
		{"default party, no ages", 0, nil, 2, 0},
		{"as many ages as guests keeps one adult", 2, []int{7, 10}, 1, 2},
		{"more ages than guests keeps one adult", 1, []int{7, 10}, 1, 2},
		{"one guest, no ages", 1, nil, 1, 0},
	}
	for _, c := range cases {
		adults, kids := PartyOf(c.guests, c.ages)
		if adults != c.adults || kids != c.kids {
			t.Errorf("%s: PartyOf(%d, %v) = %d adults, %d children; want %d, %d",
				c.name, c.guests, c.ages, adults, kids, c.adults, c.kids)
		}
	}
}
