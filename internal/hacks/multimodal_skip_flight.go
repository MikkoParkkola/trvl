package hacks

import (
	"context"
	"fmt"

	"github.com/MikkoParkkola/trvl/internal/ground"
	"github.com/MikkoParkkola/trvl/internal/models"
)

// detectMultiModalSkipFlight checks whether skipping the flight entirely and
// taking an overnight ground option (bus or train) is cheaper.
//
// The hotel night an overnight route also avoids is mentioned, never priced
// (#819).
//
// Threshold: at least 50 (in the requested currency) below the user's fare.
func detectMultiModalSkipFlight(ctx context.Context, in DetectorInput) []Hack {
	if !in.priceable() {
		return nil
	}
	target := in.target()

	// Ground search — any mode.
	originCity := cityFromCode(in.Origin)
	destCity := cityFromCode(in.Destination)
	opts := in.groundScope()
	opts.Currency = target
	groundResult, err := ground.SearchByName(ctx, originCity, destCity, in.Date, opts)
	if err != nil || !groundResult.Success || len(groundResult.Routes) == 0 {
		return nil
	}

	// Find the cheapest overnight route whose price converts into target.
	var bestPrice float64
	var bestRoute *groundRoute
	for i := range groundResult.Routes {
		r := &groundResult.Routes[i]
		// Only a live fare backs a saving; an estimate is not a quote.
		if r.Price <= 0 || r.PriceProvenance != models.PriceLive {
			continue
		}
		if !isOvernightRoute(r.Departure.Time, r.Arrival.Time) {
			continue
		}
		conv, ok := convertCurrency(ctx, r.Price, r.Currency, target)
		if !ok {
			continue
		}
		if bestRoute == nil || conv < bestPrice {
			bestPrice = conv
			bestRoute = &groundRoute{
				provider:   r.Provider,
				routeType:  r.Type,
				price:      conv,
				currency:   target,
				depCity:    r.Departure.City,
				arrCity:    r.Arrival.City,
				depTime:    r.Departure.Time,
				arrTime:    r.Arrival.Time,
				bookingURL: r.BookingURL,
			}
		}
	}

	if bestRoute == nil {
		return nil
	}

	price := in.total(nil, []float64{bestPrice})
	if !in.saves(price, 50) {
		return nil
	}

	depTime := trimToHHMM(bestRoute.depTime)
	arrTime := trimToHHMM(bestRoute.arrTime)

	fare, who := in.groundFare(bestRoute.price)
	return []Hack{{
		Type:     "multimodal_skip_flight",
		Title:    fmt.Sprintf("Skip the flight — take the overnight %s", bestRoute.routeType),
		Currency: target,
		Price:    price,
		Description: fmt.Sprintf(
			"Overnight %s %s→%s departs %s arrives %s for %.0f %s in total; the flight is %.0f %s. "+
				"Travelling overnight also skips a hotel night.",
			bestRoute.routeType, bestRoute.depCity, bestRoute.arrCity,
			depTime, arrTime,
			price, target, in.NaivePrice, target,
		),
		Risks: []string{
			"Overnight ground transport is slower; factor in comfort and rest quality",
			"Ground routes may not run daily — check the schedule for your exact date",
			"No through-check protection: if the ground leg is delayed you bear the cost",
			"Carry-on only recommended to avoid lost luggage risk",
		},
		Steps: []string{
			fmt.Sprintf("Book overnight %s %s→%s departing %s on %s (%.0f %s%s)",
				bestRoute.routeType, bestRoute.depCity, bestRoute.arrCity,
				depTime, in.Date, fare, target, who),
			"Skip booking a hotel for that night — arrive early morning rested",
			fmt.Sprintf("Check booking at: %s", bestRoute.bookingURL),
		},
		Citations: []string{bestRoute.bookingURL},
	}}
}

// groundRoute is a minimal internal struct to hold the fields we need from
// models.GroundRoute without taking a pointer into the slice (which can move).
type groundRoute struct {
	provider   string
	routeType  string
	price      float64
	currency   string
	depCity    string
	arrCity    string
	depTime    string
	arrTime    string
	bookingURL string
}

// trimToHHMM trims an ISO 8601 datetime to HH:MM. Returns the original string
// unchanged if it is already short.
func trimToHHMM(s string) string {
	if len(s) >= 16 {
		return s[11:16]
	}
	return s
}
