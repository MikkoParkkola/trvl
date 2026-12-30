package mcp

import (
	"fmt"
	"slices"

	"github.com/MikkoParkkola/trvl/internal/models"
)

// fitHotelDetailsReply sends the search_hotels_with_details reply within the
// 50 KB reply budget (see fitReply).
func fitHotelDetailsReply(req hotelSearchRequest, result *models.HotelSearchResult, need models.AccommodationNeed, hotelsWithDetails []hotelWithDetails) ([]ContentBlock, interface{}, error) {
	totalRooms := 0
	for _, h := range hotelsWithDetails {
		totalRooms += len(h.RoomTypes)
	}
	newResp := func(shown []hotelWithDetails) hotelDetailsSearchResponse {
		return hotelDetailsSearchResponse{
			Success:            result.Success,
			Count:              len(shown),
			TotalAvailable:     result.Count,
			Hotels:             shown,
			ProviderStatuses:   result.ProviderStatuses,
			Completeness:       result.Completeness,
			Suggestions:        hotelSuggestions(result, req.Options),
			MaxDistanceKm:      result.MaxDistanceKm,
			FartherOmitted:     result.FartherOmitted,
			MonthlyOmitted:     result.MonthlyOmitted,
			ImplausibleOmitted: result.ImplausibleOmitted,
			BudgetOmitted:      len(hotelsWithDetails) - len(shown),
			Error:              result.Error,
		}
	}
	// The summary describes the full enrichment, failed lookups included,
	// even when the budget cuts hotels or rooms; the note says what is shown.
	summary := hotelDetailsSummary(newResp(hotelsWithDetails), req.Location)
	stayLen := stayNights(req.CheckIn, req.CheckOut)
	cut := detailsDropStep(need, req.Options.Currency, stayLen)
	return fitReply(hotelsWithDetails, cut, func(shown []hotelWithDetails, trimmed bool) (string, any) {
		// Offers and verified_rate are rebuilt from the rooms kept, so
		// room_types, accommodation_offers and verified_rate always name the
		// same rooms. shown is this probe's own copy.
		for i := range shown {
			if h := &shown[i]; h.RoomsOmitted > 0 {
				h.priceRooms(need)
			}
		}
		resp := newResp(shown)
		if !trimmed {
			return summary, resp
		}
		shownRooms := 0
		for _, h := range shown {
			shownRooms += len(h.RoomTypes)
		}
		return summary + budgetNote(shownRooms, totalRooms, fmt.Sprintf("rooms (%d of %d hotels)", len(shown), len(hotelsWithDetails)),
			"a lower max_hotels, or hotel_rooms for one hotel"), resp
	})
}

// detailsDropStep is the budget drop step for search_hotels_with_details.
// Comparing the shortlisted hotels is the point of the tool, so it sheds bytes
// in this order: first the priciest room that is not behind a hotel's verified
// rate, from the hotel listing the most rooms; then, once no hotel has a room
// to spare, the worst rate of the room whose rate list is longest; last a whole
// hotel from the tail. Each branch reports progress only when it removed
// something, so fitReply reaches its floor (one hotel, one room, one rate)
// instead of looping. The rooms behind verified_rate are never dropped, so the
// best-fitting room and verified_rate survive the trim (MIK-12057).
func detailsDropStep(need models.AccommodationNeed, currency string, nights int) func([]hotelWithDetails) ([]hotelWithDetails, bool) {
	return func(rows []hotelWithDetails) ([]hotelWithDetails, bool) {
		if i := hotelListingMostRooms(rows); i >= 0 && cutPriciestSpareRoom(&rows[i], need, currency, nights) {
			return rows, true
		}
		if hi, ri, ok := roomWithLongestRateList(rows); ok && trimWorstRate(&rows[hi], ri, need) {
			return rows, true
		}
		if len(rows) > 1 {
			return rows[:len(rows)-1], true
		}
		return rows, false
	}
}

// hotelListingMostRooms is the position of the hotel that still lists more than
// one room and lists the most; -1 when none has a room to spare.
func hotelListingMostRooms(rows []hotelWithDetails) int {
	at := -1
	for i := range rows {
		if len(rows[i].RoomTypes) <= 1 {
			continue
		}
		if at < 0 || len(rows[i].RoomTypes) > len(rows[at].RoomTypes) {
			at = i
		}
	}
	return at
}

// cutPriciestSpareRoom drops the hotel's priciest room per night, skipping any
// room behind its leading rate so verified_rate cannot move onto a room that
// does not fit. It clones RoomTypes before the cut and reports false when only
// protected rooms remain.
func cutPriciestSpareRoom(h *hotelWithDetails, need models.AccommodationNeed, currency string, nights int) bool {
	keep := leadingRoomIndices(leadingRates(h.HotelResult, h.RoomTypes, need, h.checkedAt))
	at := priciestRoomAt(h.RoomTypes, currency, nights, func(pos int) bool { return slices.Contains(keep, pos) })
	if at < 0 {
		return false
	}
	h.RoomTypes = slices.Delete(slices.Clone(h.RoomTypes), at, at+1)
	h.RoomsOmitted++
	return true
}

// roomWithLongestRateList is the hotel and room whose inventory lists the most
// rates, the room whose rate list dominates the reply; ok is false when no room
// lists more than one rate.
func roomWithLongestRateList(rows []hotelWithDetails) (hotelAt, roomAt int, ok bool) {
	most := 1
	hotelAt, roomAt = -1, -1
	for i := range rows {
		for j := range rows[i].RoomTypes {
			if n := len(rows[i].RoomTypes[j].InventoryOptions); n > most {
				most, hotelAt, roomAt = n, i, j
			}
		}
	}
	return hotelAt, roomAt, hotelAt >= 0
}

// trimWorstRate drops the lowest-ranked rate (compareJudged) of one room,
// keeping the one it leads with, then rebuilds the hotel's offers from what is
// left so room_types, offers and verified_rate stay in step. It leaves
// RoomsOmitted untouched, since no room was dropped. The room's rate list and
// RoomTypes are cloned before the cut. False when only the leading rate is left.
func trimWorstRate(h *hotelWithDetails, roomAt int, need models.AccommodationNeed) bool {
	room := h.RoomTypes[roomAt]
	if len(room.InventoryOptions) <= 1 {
		return false
	}
	rates := judgeRoomQuotes(h.HotelResult, room, need, h.checkedAt)
	if len(rates) != len(room.InventoryOptions) {
		return false // the rates are not one per option; leave the room alone
	}
	lead, worst := 0, 0
	for i := range rates {
		if compareJudged(rates[i], rates[lead]) < 0 {
			lead = i
		}
		if compareJudged(rates[i], rates[worst]) > 0 {
			worst = i
		}
	}
	if worst == lead {
		return false
	}
	options := slices.Delete(slices.Clone(room.InventoryOptions), worst, worst+1)
	kept := slices.Clone(h.RoomTypes)
	kept[roomAt].InventoryOptions = options
	h.RoomTypes = kept
	h.priceRooms(need)
	return true
}
