package mcp

import (
	"testing"

	"github.com/MikkoParkkola/trvl/internal/models"
)

// The shared step shortens room lists, cheapest rooms staying, down to one
// room per row before any row is dropped, and never edits the source rows.
func TestRoomsBeforeRowsShortensListsThenFallsThrough(t *testing.T) {
	source := []models.HotelResult{
		{Name: "A", RoomTypes: longRooms(3, 1)},
		{Name: "B", RoomTypes: longRooms(1, 1)},
	}
	rows := append([]models.HotelResult(nil), source...)
	rowsDropped := 0
	step := roomsBeforeRows(hotelRoomList, "EUR", 1, func(r []models.HotelResult) ([]models.HotelResult, bool) {
		rowsDropped++
		return r[:len(r)-1], true
	})

	for want := 2; want >= 1; want-- {
		var ok bool
		if rows, ok = step(rows); !ok || len(rows) != 2 {
			t.Fatalf("a room cut must keep both rows, got %d rows ok=%v", len(rows), ok)
		}
		if len(rows[0].RoomTypes) != want || rows[0].RoomsOmitted != 3-want {
			t.Errorf("row A has %d rooms and omits %d, want %d and %d", len(rows[0].RoomTypes), rows[0].RoomsOmitted, want, 3-want)
		}
		if rows[0].RoomTypes[0].Name != "Room 000" {
			t.Errorf("the cheapest room must stay, kept %q first", rows[0].RoomTypes[0].Name)
		}
	}
	if rowsDropped != 0 {
		t.Fatalf("rows were dropped while a list was still long")
	}
	if rows, _ = step(rows); len(rows) != 1 || rowsDropped != 1 {
		t.Errorf("with every list at one room the step drops a row: %d rows, %d drops", len(rows), rowsDropped)
	}
	if len(source[0].RoomTypes) != 3 || source[0].RoomsOmitted != 0 {
		t.Errorf("the source row was edited: %d rooms, %d omitted", len(source[0].RoomTypes), source[0].RoomsOmitted)
	}
}
