package mcp

import (
	"time"

	"github.com/MikkoParkkola/trvl/internal/hotels"
)

// dropImplausibleRooms leaves out rooms priced as a data error, using the rule
// the hotel search applies to every provider quote. The figure judged is per
// night: the room's own nightly price if set, otherwise its stay total spread
// over nights, otherwise Price. When nights is 0 the stay length is missing,
// so a total cannot be spread and only a negative amount is refused.
func dropImplausibleRooms(rooms []hotels.RoomType, nights int) []hotels.RoomType {
	kept := rooms[:0:0]
	for _, r := range rooms {
		if r.Price < 0 || r.NightlyPrice < 0 || r.TotalPrice < 0 {
			continue
		}
		perNight := r.NightlyPrice
		switch {
		case perNight > 0:
		case r.TotalPrice > 0 && nights > 0:
			perNight = r.TotalPrice / float64(nights)
		case r.TotalPrice > 0:
			perNight = 0
		default:
			perNight = r.Price
		}
		if !hotels.ImplausibleNightlyPrice(perNight, r.Currency) {
			kept = append(kept, r)
		}
	}
	return kept
}

// knownStayNights returns how many nights the dates span, or 0 when they do
// not describe a stay.
func knownStayNights(checkIn, checkOut string) int {
	in, errIn := time.Parse("2006-01-02", checkIn)
	out, errOut := time.Parse("2006-01-02", checkOut)
	if errIn != nil || errOut != nil || !out.After(in) {
		return 0
	}
	return int(out.Sub(in).Hours() / 24)
}
