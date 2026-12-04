package main

import (
	"testing"

	"github.com/MikkoParkkola/trvl/internal/models"
)

// The share cache and the per-night scale never read a monthly rent as a
// night's price (#802).
func TestMonthlyRowsStayOutOfNightlyCLIFigures(t *testing.T) {
	rent := models.HotelResult{Name: "Flat", Price: 1200, PriceBasis: models.PriceBasisMonthly, PerNightKey: 39.45}
	hotel := models.HotelResult{Name: "Hotel", Price: 150}
	if h, ok := firstNightlyHotel(&models.HotelSearchResult{Hotels: []models.HotelResult{rent, hotel}}); !ok || h.Name != "Hotel" {
		t.Fatalf("share cache picked %q, want the nightly hotel", h.Name)
	}
	if _, ok := firstNightlyHotel(&models.HotelSearchResult{Hotels: []models.HotelResult{rent}}); ok {
		t.Fatal("a list of only monthly rents has nothing to cache")
	}
	if got := hotelScalePrice(rent); got != 39.45 {
		t.Fatalf("scale price = %v, want the per-night key 39.45", got)
	}
	if got := hotelScalePrice(hotel); got != 150 {
		t.Fatalf("scale price = %v, want 150", got)
	}
}
