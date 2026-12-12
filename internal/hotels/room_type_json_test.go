package hotels

import (
	"encoding/json"
	"testing"
)

// MIK-11197: a room type that carries a link says what the link opens when it
// is written out, and its inventory quotes do the same.
func TestRoomTypeWritesItsLinkKind(t *testing.T) {
	url := "https://www.booking.com/hotel/de/y.html?checkin=2026-07-01&checkout=2026-07-02"
	b, err := json.Marshal(RoomType{Name: "Single", Provider: "Booking.com", ProviderURL: url})
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := json.Unmarshal(b, &got); err != nil {
		t.Fatal(err)
	}
	if got["booking_url_kind"] != "offer" {
		t.Errorf("kind = %v in %s, want offer", got["booking_url_kind"], b)
	}

	b, _ = json.Marshal(RoomType{Name: "Single"})
	got = map[string]any{}
	_ = json.Unmarshal(b, &got)
	if _, has := got["booking_url_kind"]; has {
		t.Errorf("no link, yet a kind: %s", b)
	}
}
