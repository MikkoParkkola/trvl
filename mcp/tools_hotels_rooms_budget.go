package mcp

import (
	"math"
	"slices"
	"strings"

	"github.com/MikkoParkkola/trvl/internal/hotels"
	"github.com/MikkoParkkola/trvl/internal/models"
)

// hotelRoomsResponse is the hotel_rooms reply: room availability, the
// booking-readiness verdict, and how many rooms the 50 KB budget left out.
type hotelRoomsResponse struct {
	*hotels.RoomAvailability
	BookingReadiness        string   `json:"booking_readiness,omitempty"`
	BookingReadinessReasons []string `json:"booking_readiness_reasons,omitempty"`
	BudgetOmitted           int      `json:"budget_omitted,omitempty"`
}

// summaryCheapestRoom is the room the hotel_rooms summary names as cheapest:
// the lowest positive headline price, else the first room. rooms must not be
// empty.
func summaryCheapestRoom(rooms []hotels.RoomType) hotels.RoomType {
	cheapest := rooms[0]
	for _, r := range rooms[1:] {
		if r.Price > 0 && (cheapest.Price == 0 || r.Price < cheapest.Price) {
			cheapest = r
		}
	}
	return cheapest
}

// cheapestRoomAt is the index of the first room with the lowest
// roomNightlyIn, the room a budget cut keeps. rooms must not be empty.
func cheapestRoomAt(rooms []hotels.RoomType, currency string, nights int) int {
	best := 0
	for i := range rooms {
		if roomNightlyIn(rooms[i], currency, nights) < roomNightlyIn(rooms[best], currency, nights) {
			best = i
		}
	}
	return best
}

// priciestRoomAt is the position of the room that costs the most per night
// once every price is on one basis and in one currency (roomNightlyIn),
// skipping positions skip reports; -1 when every room is skipped. skip may
// be nil.
func priciestRoomAt(rooms []hotels.RoomType, currency string, nights int, skip func(pos int) bool) int {
	worst, worstPrice := -1, 0.0
	for i, r := range rooms {
		if skip != nil && skip(i) {
			continue
		}
		if p := roomNightlyIn(r, currency, nights); worst < 0 || p > worstPrice {
			worst, worstPrice = i, p
		}
	}
	return worst
}

// cutPriciestRoom takes out the room whose cheapest rate costs the most per
// night, with all its rates and its offer. The verified rate's room always
// stays: it can be the dearest and the only one that fits. The slices are
// replaced, never changed: earlier probes of the reply share them.
func (h *hotelWithDetails) cutPriciestRoom(currency string, nights int) {
	from := make(map[string]float64)
	for i, r := range h.RoomTypes {
		p := roomNightlyIn(r, currency, nights)
		if low, seen := from[h.roomKeys[i]]; !seen || p < low {
			from[h.roomKeys[i]] = p
		}
	}
	keep := ""
	if h.VerifiedRate != nil {
		keep = h.VerifiedRate.roomKey
	}
	worst := priciestAmong(h.roomKeys, from, keep)
	var rooms []hotels.RoomType
	var keys []string
	for i, r := range h.RoomTypes {
		if h.roomKeys[i] != worst {
			rooms, keys = append(rooms, r), append(keys, h.roomKeys[i])
		}
	}
	h.RoomsOmitted += len(h.RoomTypes) - len(rooms)
	h.RoomTypes, h.roomKeys = rooms, keys
	h.rates = slices.DeleteFunc(slices.Clone(h.rates), func(r judgedRate) bool { return r.roomKey == worst })
	h.AccommodationOffers = offersOf(h.rates)
}

// cutPriciestRow takes one row out of a hotel's last room, never the one that
// holds the verified rate. The offer still lists every rate of the room.
func (h *hotelWithDetails) cutPriciestRow(currency string, nights int) {
	keep := -1
	if at := slices.IndexFunc(h.rates, func(r judgedRate) bool { return r.roomKey == h.VerifiedRate.roomKey }); at >= 0 {
		want := roomInventoryQuoteKey(h.rates[at].quote)
		keep = slices.IndexFunc(h.RoomTypes, func(r hotels.RoomType) bool {
			return slices.ContainsFunc(roomInventoryQuotes(r, models.AccommodationNeed{}, h.checkedAt), func(q models.RoomInventoryQuote) bool {
				return roomInventoryQuoteKey(q) == want
			})
		})
	}
	worst := priciestRoomAt(h.RoomTypes, currency, nights, func(pos int) bool { return pos == keep })
	h.RoomTypes = slices.Delete(slices.Clone(h.RoomTypes), worst, worst+1)
	h.roomKeys = slices.Delete(slices.Clone(h.roomKeys), worst, worst+1)
	h.RoomsOmitted++
}

// countRooms counts the rooms behind the rows: one room can fill several.
func countRooms(keys []string) int {
	return len(slices.Compact(slices.Sorted(slices.Values(keys))))
}

// priciestAmong is the key with the highest price, keep left aside.
func priciestAmong(keys []string, price map[string]float64, keep string) string {
	worst, found := "", false
	for _, key := range keys {
		if key != keep && (!found || price[key] > price[worst]) {
			worst, found = key, true
		}
	}
	return worst
}

// roomNightlyIn puts a room's price on one basis for comparison: the nightly
// rate, else the stay total over the nights, else the headline price,
// converted into currency when the room is quoted in another. A room with no
// price, or no rate into currency, is +Inf: it cannot be compared, so a cut
// takes it first.
func roomNightlyIn(r hotels.RoomType, currency string, nights int) float64 {
	p := r.NightlyPrice
	if p <= 0 && r.TotalPrice > 0 {
		p = r.TotalPrice / float64(max(nights, 1))
	}
	if p <= 0 {
		p = r.Price
	}
	if p <= 0 {
		return math.Inf(1)
	}
	have, want := strings.ToUpper(strings.TrimSpace(r.Currency)), strings.ToUpper(strings.TrimSpace(currency))
	if have != "" && want != "" && have != want {
		rate, ok := convertRateFunc(have, want)
		if !ok {
			return math.Inf(1)
		}
		p *= rate
	}
	return p
}

// stayNights counts the nights between two ISO dates (layout 2006-01-02);
// 1 when either date does not parse or the stay is not positive.
func stayNights(checkIn, checkOut string) int {
	if n := knownStayNights(checkIn, checkOut); n > 0 {
		return n
	}
	return 1
}
