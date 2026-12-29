package hacks

import (
	"cmp"
	"context"
	"fmt"
	"time"

	"github.com/MikkoParkkola/trvl/internal/flights"
	"github.com/MikkoParkkola/trvl/internal/models"
)

const dateFlexMinSaving = 20.0

// detectDateFlex finds cheaper days close to the requested date, with the same
// number of days away. One Kiwi search answers for all of them.
func detectDateFlex(ctx context.Context, in DetectorInput) []Hack {
	if !in.priceable() {
		return nil
	}
	currency := in.target()
	nearby := in.NearbyDays
	if nearby == nil {
		if in.SearchOverride != nil {
			return nil // a caller with its own search never reaches the network
		}
		nearby = func(ctx context.Context) []models.FlightResult {
			return flights.NearbyDayFares(ctx, flights.DefaultClient(), in.Origin, in.Destination, in.Date, in.searchOptions(in.ReturnDate))
		}
	}

	bestDate, bestURL := "", ""
	bestPrice := in.NaivePrice
	for _, f := range nearby(ctx) {
		if len(f.Legs) == 0 || len(f.Legs[0].DepartureTime) < len(time.DateOnly) {
			continue
		}
		day := f.Legs[0].DepartureTime[:len(time.DateOnly)]
		price, ok := convertCurrency(ctx, f.Price, f.Currency, currency)
		if ok && day != in.Date && isMoney(price) && roundCents(price) < bestPrice {
			bestPrice, bestDate, bestURL = roundCents(price), day, f.BookingURL
		}
	}

	if !in.saves(bestPrice, dateFlexMinSaving) {
		return nil
	}

	when := bestDate
	if back := adjustReturnDate(in.ReturnDate, dateDelta(in.Date, bestDate)); back != "" {
		when += ", back on " + back
	}

	return []Hack{{
		Type:     "date_flex",
		Title:    "Date flexibility saves money",
		Currency: currency,
		Price:    bestPrice,
		Description: fmt.Sprintf(
			"Flying on %s costs %s %.0f; on %s it is %.0f.",
			when, currency, bestPrice, in.Date, in.NaivePrice,
		),
		Risks: []string{
			"Verify your flexibility with any hotel/accommodation bookings",
			"Prices may change between searching and booking",
		},
		Steps: []string{
			fmt.Sprintf("Search flights %s→%s on %s", in.Origin, in.Destination, when),
			"Book the cheaper date",
			"Update any hotel or connecting-transport bookings accordingly",
		},
		Citations: []string{
			cmp.Or(bestURL, googleFlightsURL(in.Destination, in.Origin, bestDate)),
		},
	}}
}

// adjustReturnDate shifts the return date by the same delta as the outbound
// date, so round-trip windows stay consistent.
func adjustReturnDate(returnDate string, delta int) string {
	if returnDate == "" {
		return ""
	}
	return addDays(returnDate, delta)
}
