package main

import (
	"fmt"

	"github.com/spf13/cobra"
)

// cliParty is the group the traveller asked for: guests is the whole party,
// children included, as in the MCP tools; the ages say which of them are
// children.
type cliParty struct {
	Guests       int
	ChildrenAges []int
	Rooms        int
}

// addPartyFlags registers --children-ages and --rooms, and --guests when the
// command does not have it yet.
func addPartyFlags(cmd *cobra.Command) {
	if cmd.Flags().Lookup("guests") == nil {
		cmd.Flags().Int("guests", 2, "Number of guests in the whole party, children included")
	}
	cmd.Flags().String("children-ages", "", "Comma-separated child ages, e.g. 7,10; the children are part of --guests (without --guests: 2 adults plus the children)")
	if cmd.Flags().Lookup("rooms") == nil {
		cmd.Flags().Int("rooms", 0, "Number of rooms (default: 1)")
	}
}

// readPartyFlags reads the party. Ages given without --guests keep the default
// two adults and add the children on top; a --guests the caller gave is the
// whole party and is never increased.
func readPartyFlags(cmd *cobra.Command) (cliParty, error) {
	raw, _ := cmd.Flags().GetString("children-ages")
	ages, err := parseSerpapiIntCSV(raw, "children-ages")
	if err != nil {
		return cliParty{}, err
	}
	for _, a := range ages {
		if a < 0 || a > 17 {
			return cliParty{}, fmt.Errorf("--children-ages must be between 0 and 17: %d", a)
		}
	}
	guests, _ := cmd.Flags().GetInt("guests")
	if !cmd.Flags().Changed("guests") {
		guests += len(ages)
	}
	rooms, _ := cmd.Flags().GetInt("rooms")
	return cliParty{Guests: guests, ChildrenAges: ages, Rooms: rooms}, nil
}
