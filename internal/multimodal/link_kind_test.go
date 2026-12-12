package multimodal

import (
	"context"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/models"
)

// MIK-11197: an assembled itinerary and each of its legs say what their link
// opens; a leg or itinerary without a link says nothing.
func TestAssembleLabelsItineraryAndLegLinks(t *testing.T) {
	r := route2("ferry", "Hub", "fly", "Helsinki", "London", 200, "EUR")
	r.BookingURL = "https://www.rome2rio.com/s/Helsinki/London"
	legs := []PricedLeg{
		{Mode: "ferry", Price: 40, Currency: "EUR", Provider: "tallink", BookingURL: "https://example.test/ferry"},
		{Mode: "fly", Price: 100, Currency: "EUR", Provider: "ryanair", BookingURL: "https://www.ryanair.com/gb/en/trip/flights/select?x=1"},
		{Mode: "train", Price: 10, Currency: "EUR"},
	}
	it, ok := assembleItinerary(context.Background(), nil, r, "Helsinki", "London", "2026-07-01", legs)
	if !ok {
		t.Fatal("expected an assembled itinerary")
	}
	if it.BookingURL == "" || it.BookingURLKind != models.BookingURLUnknown {
		t.Errorf("itinerary link %q kind %q, want unknown for a rome2rio link", it.BookingURL, it.BookingURLKind)
	}
	want := []models.BookingURLKind{models.BookingURLUnknown, models.BookingURLSearch, ""}
	for i, leg := range it.Legs {
		if leg.BookingURLKind != want[i] {
			t.Errorf("leg %d (%s) kind %q, want %q", i, leg.Mode, leg.BookingURLKind, want[i])
		}
	}
}
