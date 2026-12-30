package hotels

import (
	"testing"

	"github.com/MikkoParkkola/trvl/internal/models"
)

// A sighting without terms, then one rate ID seen with opposite refund terms:
// nobody can tell which holds, so the refund stays unknown.
func TestOppositeRefundTermsUnderOneIDStayUnknown(t *testing.T) {
	seen := func(id string, refundable *bool) models.RoomInventoryQuote {
		return models.RoomInventoryQuote{Provider: "Quayside", RateID: id, TotalPrice: 180, Currency: "EUR", Refundable: refundable}
	}
	var got []models.RoomInventoryQuote
	for _, q := range []models.RoomInventoryQuote{seen("", nil), seen("r1", boolPtr(false)), seen("r1", boolPtr(true))} {
		got = appendRoomInventoryOption(got, q)
	}
	if len(got) != 1 || got[0].RateID != "r1" || got[0].Refundable != nil {
		t.Errorf("%d options, first %+v; want r1 alone with the refund unknown", len(got), got[0])
	}
}
