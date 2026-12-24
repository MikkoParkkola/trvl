package main

import (
	"slices"
	"testing"

	"github.com/spf13/cobra"
)

func partyCmd(t *testing.T, args ...string) (cliParty, error) {
	t.Helper()
	cmd := &cobra.Command{Use: "x"}
	addPartyFlags(cmd)
	if err := cmd.ParseFlags(args); err != nil {
		t.Fatal(err)
	}
	return readPartyFlags(cmd)
}

func TestPartyFlags(t *testing.T) {
	cases := []struct {
		name   string
		args   []string
		guests int
		ages   []int
		rooms  int
	}{
		{"nothing given", nil, 2, nil, 0},
		{"ages only add the children to the default two adults", []string{"--children-ages", "7,10"}, 4, []int{7, 10}, 0},
		{"guests given are the whole party and not increased", []string{"--guests", "4", "--children-ages", "7,10"}, 4, []int{7, 10}, 0},
		{"guests only", []string{"--guests", "3", "--rooms", "2"}, 3, nil, 2},
	}
	for _, c := range cases {
		got, err := partyCmd(t, c.args...)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if got.Guests != c.guests || !slices.Equal(got.ChildrenAges, c.ages) || got.Rooms != c.rooms {
			t.Errorf("%s: party = %+v, want guests %d ages %v rooms %d", c.name, got, c.guests, c.ages, c.rooms)
		}
	}
}

func TestPartyFlagsRefuseBadAges(t *testing.T) {
	for _, bad := range []string{"seven", "7,x", "18", "-1"} {
		if _, err := partyCmd(t, "--children-ages", bad); err == nil {
			t.Errorf("--children-ages %q was accepted", bad)
		}
	}
}

func TestChildrenFlagIsHiddenOnHotels(t *testing.T) {
	cmd := hotelsCmd()
	f := cmd.Flags().Lookup("children")
	if f == nil || !f.Hidden {
		t.Fatalf("--children must stay accepted but hidden, got %+v", f)
	}
	for _, name := range []string{"children-ages", "rooms", "guests"} {
		if cmd.Flags().Lookup(name) == nil {
			t.Errorf("trvl hotels has no --%s", name)
		}
	}
}

func TestPartyFlagsOnRoomsAndPrices(t *testing.T) {
	for name, cmd := range map[string]*cobra.Command{"rooms": roomsCmd(), "prices": pricesCmd()} {
		for _, flag := range []string{"guests", "children-ages", "rooms"} {
			if cmd.Flags().Lookup(flag) == nil {
				t.Errorf("trvl %s has no --%s", name, flag)
			}
		}
	}
}
