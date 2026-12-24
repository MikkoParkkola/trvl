package models

import "testing"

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
