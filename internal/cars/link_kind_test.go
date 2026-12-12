package cars

import (
	"testing"

	"github.com/MikkoParkkola/trvl/internal/models"
)

// MIK-11197: a car offer that has a link says what the link opens, and one
// without a link says nothing.
func TestCarOfferLabelsItsLink(t *testing.T) {
	with, ok := normalizeCarOffer(map[string]any{
		"price":    map[string]any{"amount": 120.0, "currency": "eur"},
		"name":     "Compact",
		"provider": "Skyscanner",
		"url":      "https://example.test/rent/42",
	}, SearchOptions{})
	if !ok {
		t.Fatal("offer rejected")
	}
	if with.BookingURL == "" || with.BookingURLKind != models.BookingURLUnknown {
		t.Errorf("link %q kind %q, want unknown: no verified builder sits behind a car link", with.BookingURL, with.BookingURLKind)
	}

	without, ok := normalizeCarOffer(map[string]any{
		"price": map[string]any{"amount": 90.0}, "name": "Mini",
	}, SearchOptions{})
	if !ok {
		t.Fatal("offer rejected")
	}
	if without.BookingURL != "" || without.BookingURLKind != "" {
		t.Errorf("no link, yet kind %q", without.BookingURLKind)
	}
}
