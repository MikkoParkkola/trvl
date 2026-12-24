package mcp

import (
	"context"
	"slices"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/hotels"
)

// MIK-11564: hotel_prices and hotel_rooms take the party like search_hotels.

func TestHotelPricesPassesTheParty(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	calls := stubHotelPrices(t)
	reply := callGroundTool(t, "hotel_prices", priceArgsWith(map[string]any{
		"hotel_id": "/g/11b6d4_v_4", "children_ages": []any{float64(7), float64(10)}, "rooms": float64(2),
	}))
	if reply.isError {
		t.Fatalf("isError: %s", reply.errText)
	}
	if len(*calls) != 1 {
		t.Fatalf("lookups = %d, want 1", len(*calls))
	}
	got := (*calls)[0]
	// Ages without guests: the default two adults plus the two children.
	if got.Guests != 4 || !slices.Equal(got.ChildrenAges, []int{7, 10}) || got.Rooms != 2 {
		t.Errorf("opts = guests %d ages %v rooms %d; want 4, [7 10], 2", got.Guests, got.ChildrenAges, got.Rooms)
	}
}

func TestHotelRoomsPassesTheParty(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	origRooms := getRoomAvailabilityWithOptsFunc
	t.Cleanup(func() { getRoomAvailabilityWithOptsFunc = origRooms })
	var seen []hotels.RoomSearchOptions
	getRoomAvailabilityWithOptsFunc = func(_ context.Context, opts hotels.RoomSearchOptions) (*hotels.RoomAvailability, error) {
		seen = append(seen, opts)
		return &hotels.RoomAvailability{Success: true, HotelID: opts.HotelID}, nil
	}
	reply := callGroundTool(t, "hotel_rooms", map[string]any{
		"hotel_id": "/g/11b6d4_v_4", "check_in": "2027-04-10", "check_out": "2027-04-12",
		"guests": float64(4), "children_ages": []any{float64(7), float64(10)},
	})
	if reply.isError {
		t.Fatalf("isError: %s", reply.errText)
	}
	if len(seen) != 1 || seen[0].Guests != 4 || !slices.Equal(seen[0].ChildrenAges, []int{7, 10}) {
		t.Fatalf("room options = %+v, want guests 4 with ages [7 10]", seen)
	}
}

func TestHotelPricesWithoutPartyKeepsTheDefault(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	calls := stubHotelPrices(t)
	reply := callGroundTool(t, "hotel_prices", priceArgsWith(map[string]any{"hotel_id": "/g/11b6d4_v_4"}))
	if reply.isError || len(*calls) != 1 {
		t.Fatalf("isError %v, calls %d", reply.isError, len(*calls))
	}
	if got := (*calls)[0]; got.Guests != 0 || len(got.ChildrenAges) != 0 || got.Rooms != 0 {
		t.Errorf("no party given must leave the options at their default, got %+v", got)
	}
}

func TestHotelPartyRefusesAgesOutsideZeroToSeventeen(t *testing.T) {
	calls := stubHotelPrices(t)
	for _, age := range []float64{-1, 18} {
		reply := callGroundTool(t, "hotel_prices", priceArgsWith(map[string]any{
			"hotel_id": "/g/11b6d4_v_4", "children_ages": []any{age},
		}))
		if !reply.isError {
			t.Errorf("age %v was accepted", age)
		}
	}
	if len(*calls) != 0 {
		t.Errorf("a lookup was made with an invalid age: %+v", *calls)
	}
}

func TestHotelPartyInputsAreOnBothTools(t *testing.T) {
	for name, tool := range map[string]ToolDef{"hotel_prices": hotelPricesTool(), "hotel_rooms": hotelRoomsTool()} {
		for _, p := range []string{"guests", "children_ages", "rooms"} {
			if _, ok := tool.InputSchema.Properties[p]; !ok {
				t.Errorf("%s has no %s input", name, p)
			}
			for _, r := range tool.InputSchema.Required {
				if r == p {
					t.Errorf("%s: %s must stay optional", name, p)
				}
			}
		}
	}
}
