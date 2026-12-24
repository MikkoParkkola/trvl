package mcp

import (
	"slices"

	"github.com/MikkoParkkola/trvl/internal/hotels"
	"github.com/MikkoParkkola/trvl/internal/models"
)

// MIK-11569: a list tool whose rows carry room lists shortens those lists
// before it drops a single row. One very long list on a top row otherwise
// takes every row below it out of the reply.

// roomsShortenedNote is the summary line of a reply whose room lists were
// shortened to fit the budget while every hotel stayed.
const roomsShortenedNote = "\n\nSome hotels list fewer rooms (rooms_omitted), the cheapest first, to fit the 50 KB result budget; hotel_rooms lists them all."

// roomList reaches the room list of a row and the counter that says how many
// rooms were left out of it.
type roomList[T any] func(row *T) (rooms *[]models.Room, omitted *int)

// roomsBeforeRows wraps a drop step for ranked rows: while any row lists more
// than one room, it removes the priciest room of the longest list (the cheapest
// rooms stay) and counts it in the row; only when every row is down to one
// room does it fall through to dropRows. The lists it edits are copied first,
// so the search result the rows came from is left as it was.
func roomsBeforeRows[T any](at roomList[T], currency string, nights int, dropRows func([]T) ([]T, bool)) func([]T) ([]T, bool) {
	return func(rows []T) ([]T, bool) {
		longest, most := -1, 1
		for i := range rows {
			if list, _ := at(&rows[i]); len(*list) > most {
				longest, most = i, len(*list)
			}
		}
		if longest < 0 {
			return dropRows(rows)
		}
		list, omitted := at(&rows[longest])
		kept := slices.Clone(*list)
		i := priciestModelRoom(kept, currency, nights)
		*list = slices.Delete(kept, i, i+1)
		*omitted++
		return rows, true
	}
}

// priciestModelRoom is the position of the room that costs the most per night
// once prices share one basis and currency, as roomNightlyIn compares them.
func priciestModelRoom(rooms []models.Room, currency string, nights int) int {
	worst, worstPrice := 0, -1.0
	for i, r := range rooms {
		p := roomNightlyIn(hotels.RoomType{
			NightlyPrice: r.NightlyPrice, TotalPrice: r.TotalPrice, Price: r.Price, Currency: r.Currency,
		}, currency, nights)
		if p > worstPrice {
			worst, worstPrice = i, p
		}
	}
	return worst
}

// hotelRoomList is the roomList of a search_hotels row.
func hotelRoomList(row *models.HotelResult) (*[]models.Room, *int) {
	return &row.RoomTypes, &row.RoomsOmitted
}

// hotelRowsDrop is the budget drop step of search_hotels: room lists first,
// then the last hotel that is not pinned.
func hotelRowsDrop(pinned func(models.HotelResult) bool, currency string, nights int) func([]models.HotelResult) ([]models.HotelResult, bool) {
	return roomsBeforeRows(hotelRoomList, currency, nights, dropTail(pinned))
}
