package mcp

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/models"
)

// MIK-11569: one very long room list on a top row must not push every hotel
// below it out of the 50 KB reply. Room lists are shortened first (cheapest
// rooms stay, the row says how many were left out); hotels go only after that.

// longRooms is n rooms of one hotel, the cheapest named "Room 000", each
// padded so the whole list is far over the reply budget.
func longRooms(n, pad int) []models.Room {
	rooms := make([]models.Room, n)
	for i := range rooms {
		rooms[i] = models.Room{
			Name:        fmt.Sprintf("Room %03d", i),
			Price:       float64(100 + i),
			Currency:    "EUR",
			Description: strings.Repeat("r", pad),
		}
	}
	return rooms
}

// shownHotel returns the row of the named hotel in a reply body.
func shownHotel(body map[string]any, name string) (map[string]any, bool) {
	list, _ := body["hotels"].([]any)
	for _, item := range list {
		row, _ := item.(map[string]any)
		if row["name"] == name {
			return row, true
		}
	}
	return nil, false
}

func TestSearchHotelsKeepsTheListWhenOneRowCarriesALongRoomList(t *testing.T) {
	rows := budgetHotelFixture(100, 300)
	rows[1].RoomTypes = longRooms(200, 300) // about 80 KB on one row, at rank 2
	stubHotelSearch(t, rows)

	body := searchHotelsUnderPromise(t, budgetHotelArgs).structured
	shown := rowNames(body, "hotels", "name")

	// As many hotels as fit stay, far more than the two a collapse leaves.
	if len(shown) < 20 {
		t.Fatalf("hotels shown = %d of 100, want at least 20; the long row took the rest with it", len(shown))
	}
	long, ok := shownHotel(body, "Hotel 001")
	if !ok {
		t.Fatalf("the hotel with the long room list is not in the reply: %v", shown)
	}

	// Its room list is shortened, cheapest rooms first, and the row says how many went.
	rooms, _ := long["room_types"].([]any)
	if len(rooms) == 0 || len(rooms) >= 200 {
		t.Fatalf("rooms kept = %d of 200, want a shortened list", len(rooms))
	}
	if left := bodyInt(long, "rooms_omitted"); left != 200-len(rooms) {
		t.Errorf("rooms_omitted = %d, want %d", left, 200-len(rooms))
	}
	var names []string
	for _, r := range rooms {
		room, _ := r.(map[string]any)
		name, _ := room["name"].(string)
		names = append(names, name)
	}
	if !slices.Contains(names, "Room 000") {
		t.Errorf("the cheapest room was cut: kept %v", names)
	}
	if slices.Contains(names, "Room 199") {
		t.Errorf("the priciest room stayed while rooms were cut: %v", names)
	}

	// A row that was never over budget carries no omission.
	if plain, ok := shownHotel(body, "Hotel 000"); ok && bodyInt(plain, "rooms_omitted") != 0 {
		t.Errorf("a row with no rooms says rooms_omitted = %v", plain["rooms_omitted"])
	}
}
