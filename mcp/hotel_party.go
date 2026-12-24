package mcp

import (
	"fmt"
	"maps"

	"github.com/MikkoParkkola/trvl/internal/preferences"
)

// hotelPricesTool and hotelRoomsTool are the base definitions plus the party
// inputs, so both tools name and describe the party the same way.
func hotelPricesTool() ToolDef {
	tool := hotelPricesToolBase()
	maps.Copy(tool.InputSchema.Properties, hotelPartyProperties())
	return tool
}

func hotelRoomsTool() ToolDef {
	tool := hotelRoomsToolBase()
	maps.Copy(tool.InputSchema.Properties, hotelPartyProperties())
	return tool
}

// hotelPartyArgs reads the party of a hotel call. guests is the whole party,
// children included. When the caller gives no guests the party is the default
// adults plus the children whose ages were given: the profile's companions
// plus the user, else two. A guests the caller did give is never increased.
func hotelPartyArgs(args map[string]any, prefs *preferences.Preferences) (guests int, childAges []int, rooms int) {
	childAges = argIntSlice(args, "children_ages")
	guests = argInt(args, "guests", 0)
	if guests == 0 {
		guests = 2
		if prefs != nil && prefs.DefaultCompanions > 0 {
			guests = prefs.DefaultCompanions + 1
		}
		guests += len(childAges)
	}
	return guests, childAges, argInt(args, "rooms", 0)
}

// givenHotelParty is the party for the room and price tools. A call that names
// no party leaves it zero, so the lookup keeps its default (two adults, one
// room) and a Booking.com link keeps the party it was made for; the default is
// two adults, never the saved companion count. Ages outside 0 to 17 are
// refused, as on the command line.
func givenHotelParty(args map[string]any) (guests int, childAges []int, rooms int, err error) {
	_, hasGuests := args["guests"]
	_, hasAges := args["children_ages"]
	_, hasRooms := args["rooms"]
	if !hasGuests && !hasAges && !hasRooms {
		return 0, nil, 0, nil
	}
	guests, childAges, rooms = hotelPartyArgs(args, nil)
	for _, a := range childAges {
		if a < 0 || a > 17 {
			return 0, nil, 0, fmt.Errorf("children_ages must be between 0 and 17: %d", a)
		}
	}
	return guests, childAges, rooms, nil
}

// hotelPartyProperties are the party inputs of the room and price tools, named
// as in search_hotels. Without them a lookup prices 2 adults in one room.
func hotelPartyProperties() map[string]Property {
	return map[string]Property{
		"guests":        {Type: "integer", Description: "Number of guests in the whole party, children included (default: 2 adults, plus one guest per child age given)"},
		"children_ages": {Type: "array", Description: "Child ages 0 to 17, e.g. [7,10]; the children are part of guests", Items: &Property{Type: "integer"}},
		"rooms":         {Type: "integer", Description: "Number of rooms (default: 1). Prices are for one room; a reply for several rooms says so in its notice"},
	}
}
