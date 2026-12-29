package mcp

import (
	"fmt"

	"github.com/MikkoParkkola/trvl/internal/models"
)

// fitHotelDetailsReply sends the search_hotels_with_details reply within the
// 50 KB reply budget (see fitReply).
func fitHotelDetailsReply(req hotelSearchRequest, result *models.HotelSearchResult, hotelsWithDetails []hotelWithDetails) ([]ContentBlock, interface{}, error) {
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
	cut := detailsDropStep(req.Options.Currency, stayNights(req.CheckIn, req.CheckOut))
	return fitReply(hotelsWithDetails, cut, func(shown []hotelWithDetails, trimmed bool) (string, any) {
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
// Rooms go before hotels, since comparing the shortlisted hotels is the point
// of the tool: the priciest room of the hotel listing the most, then the
// priciest row where one room fills several, then hotels from the tail.
// Floor: one hotel with one row. The room and the row behind a hotel's
// verified rate are never cut (cutPriciestRoom, cutPriciestRow).
func detailsDropStep(currency string, nights int) func([]hotelWithDetails) ([]hotelWithDetails, bool) {
	return func(rows []hotelWithDetails) ([]hotelWithDetails, bool) {
		most, listed := -1, 1
		longest, length := -1, 1
		for i := range rows {
			if n := len(rows[i].RoomTypes); n > length {
				longest, length = i, n
			}
			if n := countRooms(rows[i].roomKeys); n > listed {
				most, listed = i, n
			}
		}
		switch {
		case most >= 0:
			rows[most].cutPriciestRoom(currency, nights)
			return rows, true
		case longest >= 0:
			rows[longest].cutPriciestRow(currency, nights)
			return rows, true
		case len(rows) > 1:
			return rows[:len(rows)-1], true
		}
		return rows, false
	}
}
