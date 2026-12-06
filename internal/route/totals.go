package route

import (
	"math"
	"time"

	"github.com/MikkoParkkola/trvl/internal/models"
)

// segmentTimeout bounds each flight or ground leg search (MIK-11054). Plain
// flight searches took 13-18 s and ground searches up to 21 s in the
// 2026-12-06 collection; with 10 s, route returned itineraries on 2 of 5
// routes, with 60 s on 5 of 5, finishing in 1-48 s, inside the CLI's 120 s
// default timeout.
const segmentTimeout = 60 * time.Second

// withTotals sets an itinerary's total and currency from its legs
// (MIK-11055). A leg without a fare (a timetable-only result), or legs whose
// fares are not all in one currency, make the total unknown: 0 with
// price_provenance "unavailable", never a partial or mixed-currency sum.
func withTotals(it models.RouteItinerary) models.RouteItinerary {
	total, currency := 0.0, ""
	for _, l := range it.Legs {
		if l.Price <= 0 || l.Currency == "" || (currency != "" && l.Currency != currency) {
			it.TotalPrice = 0
			it.PriceProvenance = models.PriceUnavailable
			return it
		}
		currency = l.Currency
		total += l.Price
	}
	it.TotalPrice = math.Round(total*100) / 100
	it.Currency = currency
	it.PriceProvenance = ""
	return it
}

// rankPrice is the price used to order and compare itineraries: an unknown
// total ranks after every known one.
func rankPrice(it models.RouteItinerary) float64 {
	if it.PriceProvenance == models.PriceUnavailable {
		return math.Inf(1)
	}
	return it.TotalPrice
}
