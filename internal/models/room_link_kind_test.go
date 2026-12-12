package models

import (
	"encoding/json"
	"testing"
)

// MIK-11197: a room, a provider price or an inventory quote that carries a
// link says what the link opens when it is written out, wherever it was built.
func TestRoomLinksCarryAKindWhenMarshalled(t *testing.T) {
	dated := "https://www.booking.com/hotel/fr/x.html?checkin=2026-07-01&checkout=2026-07-03"
	cases := map[string]any{
		"room":     Room{Name: "Twin", Provider: "Booking.com", ProviderURL: dated},
		"price":    ProviderPrice{Provider: "Booking.com", ProviderURL: dated},
		"quote":    RoomInventoryQuote{Provider: "Booking.com", ProviderURL: dated},
		"room ptr": &Room{Name: "Twin", Provider: "Booking.com", ProviderURL: dated},
	}
	for name, v := range cases {
		b, err := json.Marshal(v)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		var got map[string]any
		if err := json.Unmarshal(b, &got); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if got["booking_url_kind"] != string(BookingURLOffer) {
			t.Errorf("%s: booking_url_kind = %v in %s, want offer", name, got["booking_url_kind"], b)
		}
		if got["provider_url"] != dated {
			t.Errorf("%s: provider_url changed: %v", name, got["provider_url"])
		}
	}

	for name, v := range map[string]any{
		"room":  Room{Name: "Twin"},
		"price": ProviderPrice{Provider: "X"},
		"quote": RoomInventoryQuote{Provider: "X"},
	} {
		b, _ := json.Marshal(v)
		var got map[string]any
		_ = json.Unmarshal(b, &got)
		if _, has := got["booking_url_kind"]; has {
			t.Errorf("%s without a link has a kind: %s", name, b)
		}
	}
}

// Reading the output back must not choke on the kind; the plain decode keeps
// the field, and the next marshal derives it again from the link.
func TestRoomRoundTripIgnoresTheDerivedKind(t *testing.T) {
	in := Room{Name: "Twin", Provider: "Booking.com", ProviderURL: "https://example.test/r"}
	b, err := json.Marshal(in)
	if err != nil {
		t.Fatal(err)
	}
	var out Room
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatal(err)
	}
	if out.ProviderURL != in.ProviderURL || out.Name != in.Name {
		t.Errorf("round trip = %+v", out)
	}
}
