package mcp

import (
	"context"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/hotels"
	"github.com/MikkoParkkola/trvl/internal/models"
)

// MIK-11348 round 2: the detailed hotel search fetches fresh room prices after
// the search's own plausibility check; a data-error room price must not reach
// the reply.
func TestDetailsDropsImplausibleRoomPrice(t *testing.T) {
	stubNightlyAndMonthly(t)
	searchHotelsFunc = func(context.Context, string, hotels.HotelSearchOptions) (*models.HotelSearchResult, error) {
		return &models.HotelSearchResult{Success: true, Count: 1, Hotels: []models.HotelResult{
			{Name: "Hotel Rooms", HotelID: "/g/rooms", Price: 90, Currency: "EUR", PropertyType: "hotel"},
		}}, nil
	}
	getRoomAvailabilityWithOptsFunc = func(context.Context, hotels.RoomSearchOptions) (*hotels.RoomAvailability, error) {
		return &hotels.RoomAvailability{Success: true, HotelID: "/g/rooms", Rooms: []hotels.RoomType{
			{Name: "Double", Price: 90, TotalPrice: 270, Currency: "EUR", Provider: "booking"},
			{Name: "Penthouse", Price: 17033665, TotalPrice: 17033665, Currency: "EUR", Provider: "agoda"},
		}}, nil
	}
	reply := callGroundTool(t, "search_hotels_with_details", stayArgs)
	if reply.isError {
		t.Fatalf("isError: %s", reply.errText)
	}
	list, _ := reply.structured["hotels"].([]any)
	if len(list) != 1 {
		t.Fatalf("hotels = %d, want 1", len(list))
	}
	rooms, _ := list[0].(map[string]any)["room_types"].([]any)
	var names []string
	for _, r := range rooms {
		names = append(names, asString(r.(map[string]any)["name"]))
	}
	if len(names) != 1 || names[0] != "Double" {
		t.Fatalf("rooms = %v, want only the Double", names)
	}
}
