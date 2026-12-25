package hacks

import (
	"context"
	"fmt"
)

// detectDateFlex searches ±3 days around the requested departure date and
// flags cheaper alternatives when the saving exceeds a threshold.
const dateFlexWindow = 3 // days each direction
const dateFlexMinSaving = 20.0

// detectDateFlex finds cheaper dates within ±3 days of the requested date.
func detectDateFlex(ctx context.Context, in DetectorInput) []Hack {
	if !in.priceable() {
		return nil
	}
	currency := in.target()

	// Channel to collect results from parallel searches.
	type searchResult struct {
		date  string
		price float64
	}

	ch := make(chan searchResult, dateFlexWindow*2)
	pending := 0

	for delta := -dateFlexWindow; delta <= dateFlexWindow; delta++ {
		if delta == 0 {
			continue
		}
		altDate := addDays(in.Date, delta)
		if altDate == "" {
			continue
		}
		pending++

		returnDate := adjustReturnDate(in.ReturnDate, delta)

		go func(d, ret string) {
			ch <- searchResult{date: d, price: in.total([]float64{in.fare(ctx, in.Origin, in.Destination, d, ret)}, nil)}
		}(altDate, returnDate)
	}

	bestDate := ""
	bestPrice := in.NaivePrice

	for i := 0; i < pending; i++ {
		r := <-ch
		if isMoney(r.price) && r.price < bestPrice {
			bestPrice = r.price
			bestDate = r.date
		}
	}

	if !in.saves(bestPrice, dateFlexMinSaving) {
		return nil
	}

	return []Hack{{
		Type:     "date_flex",
		Title:    "Date flexibility saves money",
		Currency: currency,
		Price:    bestPrice,
		Description: fmt.Sprintf(
			"Flying on %s costs %s %.0f; on %s it is %.0f.",
			bestDate, currency, bestPrice, in.Date, in.NaivePrice,
		),
		Risks: []string{
			"Verify your flexibility with any hotel/accommodation bookings",
			"Prices may change between searching and booking",
		},
		Steps: []string{
			fmt.Sprintf("Search flights %s→%s on %s", in.Origin, in.Destination, bestDate),
			"Book the cheaper date",
			"Update any hotel or connecting-transport bookings accordingly",
		},
		Citations: []string{
			googleFlightsURL(in.Destination, in.Origin, bestDate),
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
