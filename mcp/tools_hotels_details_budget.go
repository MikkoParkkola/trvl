package mcp

import (
	"fmt"
	"reflect"
	"slices"
	"time"

	"github.com/MikkoParkkola/trvl/internal/hotels"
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
// in this order: first a spare room (the priciest that keeps verified_rate),
// then, once no hotel has a room to spare, one rate of the room whose rate list
// is longest, last a whole hotel from the tail. Each branch reports progress
// only when it removed something, so fitReply stops instead of looping -- at its
// floor (one hotel, one room, one rate), or earlier when no single cut keeps a
// hotel's verified_rate even though rooms remain. Every cut is confirmed against
// the hotel's verified_rate before it is kept, so the best-fitting room and
// verified_rate survive the trim however the rooms group (MIK-12057).
func detailsDropStep(need models.AccommodationNeed, currency string, nights int) func([]hotelWithDetails) ([]hotelWithDetails, bool) {
	return func(rows []hotelWithDetails) ([]hotelWithDetails, bool) {
		if dropSpareRoom(rows, need, currency, nights) {
			return rows, true
		}
		if trimWorstRate(rows, need) {
			return rows, true
		}
		if len(rows) > 1 {
			return rows[:len(rows)-1], true
		}
		return rows, false
	}
}

// verifiedRateNow is the hotel's verified_rate as it stands -- the value a cut
// must leave unchanged.
func verifiedRateNow(h hotelWithDetails, need models.AccommodationNeed) *hotelVerifiedRate {
	return verifiedRateOf(leadingRates(h.HotelResult, h.RoomTypes, need, h.checkedAt))
}

// keepsVerifiedRate reports whether rebuilding the hotel from kept rooms leaves
// verified_rate equal to want: same room, price, link, basis, freshness and
// terms. hotelVerifiedRate carries no offer id and no rate list, so a cut that
// only renumbers an offer or shortens an inventory list never trips it, while a
// cut that regroups the rooms and moves or degrades the shown rate does. A
// hotel with no verified rate (want nil) has nothing to protect, so any cut is
// allowed. want is the caller's cached verifiedRateNow, so a probed candidate
// judges the rooms once, not twice.
func keepsVerifiedRate(want *hotelVerifiedRate, hotel models.HotelResult, kept []hotels.RoomType, need models.AccommodationNeed, checkedAt time.Time) bool {
	if want == nil {
		return true
	}
	return reflect.DeepEqual(want, verifiedRateOf(leadingRates(hotel, kept, need, checkedAt)))
}

// dropSpareRoom drops one spare room: the priciest per night whose removal
// leaves verified_rate unchanged, preferring the hotel that lists the most
// rooms so the comparison keeps its breadth. It tries every hotel and every
// spare room before giving up, so a droppable room is never skipped in favour
// of trimming rates or dropping a whole hotel. false when no hotel can shed a
// room without moving its verified rate.
func dropSpareRoom(rows []hotelWithDetails, need models.AccommodationNeed, currency string, nights int) bool {
	order := make([]int, len(rows))
	for i := range order {
		order[i] = i
	}
	slices.SortStableFunc(order, func(a, b int) int { return len(rows[b].RoomTypes) - len(rows[a].RoomTypes) })
	for _, hi := range order {
		h := &rows[hi]
		if len(h.RoomTypes) <= 1 {
			continue
		}
		want := verifiedRateNow(*h, need)
		tried := make(map[int]bool, len(h.RoomTypes))
		for {
			at := priciestRoomAt(h.RoomTypes, currency, nights, func(pos int) bool { return tried[pos] })
			if at < 0 {
				break
			}
			kept := slices.Delete(slices.Clone(h.RoomTypes), at, at+1)
			if keepsVerifiedRate(want, h.HotelResult, kept, need, h.checkedAt) {
				h.RoomTypes = kept
				h.RoomsOmitted++
				return true
			}
			tried[at] = true
		}
	}
	return false
}

// trimWorstRate drops one rate, trying the rooms whose rate lists are longest
// first (they dominate the reply). Within a room it keeps the lowest-ranked
// rate whose removal leaves verified_rate unchanged (see trimRoomsWorstRate).
// Every room with a spare rate is tried before the step gives up, so one
// untrimmable room never costs a whole hotel. false when no rate anywhere can
// go without moving its hotel's verified rate.
func trimWorstRate(rows []hotelWithDetails, need models.AccommodationNeed) bool {
	type candidate struct{ hotelAt, roomAt, rates int }
	var cands []candidate
	for i := range rows {
		for j := range rows[i].RoomTypes {
			if n := len(rows[i].RoomTypes[j].InventoryOptions); n > 1 {
				cands = append(cands, candidate{i, j, n})
			}
		}
	}
	slices.SortStableFunc(cands, func(a, b candidate) int { return b.rates - a.rates })
	for _, c := range cands {
		if trimRoomsWorstRate(&rows[c.hotelAt], c.roomAt, need) {
			return true
		}
	}
	return false
}

// trimRoomsWorstRate drops one rate from a single room, trying the rates
// lowest-ranked first (compareJudged) and keeping the first whose removal leaves
// verified_rate unchanged, then rebuilds the hotel's offers (RoomsOmitted stays
// put, no room was dropped). The ranking is only the order to try; the
// verified-rate check decides what may go, so an unpriced option that outranks
// the real rate, or a room of equal rates, trims safely instead of erroring.
// The room's rate list and RoomTypes are cloned before the cut. false when the
// rates are not one per option, or none can go without moving verified_rate.
func trimRoomsWorstRate(h *hotelWithDetails, roomAt int, need models.AccommodationNeed) bool {
	room := h.RoomTypes[roomAt]
	rates := judgeRoomQuotes(h.HotelResult, room, need, h.checkedAt)
	if len(rates) != len(room.InventoryOptions) {
		return false // the rates are not one per option; leave the room alone
	}
	order := make([]int, len(rates))
	for i := range order {
		order[i] = i
	}
	// Worst (highest compareJudged) first: the least valuable rate to lose.
	slices.SortStableFunc(order, func(a, b int) int { return compareJudged(rates[b], rates[a]) })
	want := verifiedRateNow(*h, need)
	for _, qi := range order {
		kept := slices.Clone(h.RoomTypes)
		kept[roomAt].InventoryOptions = slices.Delete(slices.Clone(room.InventoryOptions), qi, qi+1)
		if keepsVerifiedRate(want, h.HotelResult, kept, need, h.checkedAt) {
			h.RoomTypes = kept
			h.priceRooms(need)
			return true
		}
	}
	return false
}
