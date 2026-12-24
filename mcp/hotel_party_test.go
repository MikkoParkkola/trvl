package mcp

import (
	"context"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/models"
)

// MIK-11564: guests is the whole party. Child ages given without guests keep
// the default two adults; they must not shrink them to one.
func TestHotelSearchRequestPartyFromGuestsAndAges(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	base := func(extra map[string]any) map[string]any {
		args := map[string]any{"location": "Vienna", "check_in": "2027-04-10", "check_out": "2027-04-12"}
		for k, v := range extra {
			args[k] = v
		}
		return args
	}
	cases := []struct {
		name         string
		extra        map[string]any
		adults, kids int
	}{
		{"ages only", map[string]any{"children_ages": []any{float64(7), float64(10)}}, 2, 2},
		{"guests and ages", map[string]any{"guests": float64(4), "children_ages": []any{float64(7), float64(10)}}, 2, 2},
		{"guests only", map[string]any{"guests": float64(3)}, 3, 0},
		// The caller's number is the whole party; ages are never added to it.
		{"caller's guests are not increased", map[string]any{"guests": float64(2), "children_ages": []any{float64(7), float64(10)}}, 1, 2},
		{"nothing given", nil, 2, 0},
	}
	for _, c := range cases {
		req, err := buildHotelSearchRequestCtx(context.Background(), base(c.extra))
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		adults, kids := models.PartyOf(req.Options.Guests, req.Options.ChildrenAges)
		if adults != c.adults || kids != c.kids {
			t.Errorf("%s: party = %d adults, %d children (guests %d); want %d and %d",
				c.name, adults, kids, req.Options.Guests, c.adults, c.kids)
		}
	}
}
