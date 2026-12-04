package hotels

import (
	"strconv"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/models"
)

// BenchmarkAppendRoomInventoryOption merges 60 Booking.com quotes over 20
// room names, three rates each, the shape of a large room page (#890). Each
// append compares the quote against every listed option, so this tracks the
// quadratic merge as pages grow.
func BenchmarkAppendRoomInventoryOption(b *testing.B) {
	quotes := make([]models.RoomInventoryQuote, 0, 60)
	for r := 0; r < 20; r++ {
		for rate := 0; rate < 3; rate++ {
			quotes = append(quotes, models.RoomInventoryQuote{
				Provider:         "booking",
				ProviderRoomName: "Room " + strconv.Itoa(r),
				RateID:           strconv.Itoa(r*3 + rate),
				NightlyPrice:     float64(100 + r),
				TotalPrice:       float64(300 + r),
				Currency:         "EUR",
			})
		}
	}
	b.ReportAllocs()
	for b.Loop() {
		var options []models.RoomInventoryQuote
		for _, q := range quotes {
			options = appendRoomInventoryOption(options, q)
		}
	}
}
