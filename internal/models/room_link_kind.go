package models

import "encoding/json"

// The room, provider-price and inventory-quote types carry a link in
// ProviderURL and are built in many places. Instead of labelling each builder,
// each fills BookingURLKind when it is marshalled (MIK-11197), the way
// ProviderStatus fills its reason: the kind is derived from the same link and
// provider, never guessed up to offer, and absent without a link. The keys
// are the struct tags.

// MarshalJSON fills booking_url_kind from the room's provider link.
func (r Room) MarshalJSON() ([]byte, error) {
	type plain Room
	r.BookingURLKind = ClassifyBookingURL(r.Provider, r.ProviderURL)
	return json.Marshal(plain(r))
}

// MarshalJSON fills booking_url_kind from the provider's link.
func (p ProviderPrice) MarshalJSON() ([]byte, error) {
	type plain ProviderPrice
	p.BookingURLKind = ClassifyBookingURL(p.Provider, p.ProviderURL)
	return json.Marshal(plain(p))
}

// MarshalJSON fills booking_url_kind from the quote's provider link.
func (q RoomInventoryQuote) MarshalJSON() ([]byte, error) {
	type plain RoomInventoryQuote
	q.BookingURLKind = ClassifyBookingURL(q.Provider, q.ProviderURL)
	return json.Marshal(plain(q))
}
