package hotels

import (
	"encoding/json"

	"github.com/MikkoParkkola/trvl/internal/models"
)

// MarshalJSON fills booking_url_kind from the room's provider link, the same
// way models.Room does (MIK-11197). The keys are the struct tags.
func (r RoomType) MarshalJSON() ([]byte, error) {
	type plain RoomType
	r.BookingURLKind = models.ClassifyBookingURL(r.Provider, r.ProviderURL)
	return json.Marshal(plain(r))
}
