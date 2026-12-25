package hacks

import (
	"context"
	"fmt"
	"strings"

	"github.com/MikkoParkkola/trvl/internal/flights"
	"github.com/MikkoParkkola/trvl/internal/ground"
	"github.com/MikkoParkkola/trvl/internal/models"
)

// returnSplitFlightSearch is the flight search seam (overridable in tests).
// Mirrors splitSearchFunc.
var returnSplitFlightSearch = flights.SearchFlights

// returnSplitGroundSearch is the ground search seam (overridable in tests).
var returnSplitGroundSearch = ground.SearchByName

// detectMultiModalReturnSplit checks whether an open-jaw with a mode swap
// (fly out, return by ground or vice versa) is cheaper than a round-trip.
//
// An overnight ground leg's hotel night is mentioned, never priced (#819).
// Threshold: at least 50 below the round trip, as in the other multimodal
// detectors. A fare that does not convert into the requested currency is
// skipped.
func detectMultiModalReturnSplit(ctx context.Context, in DetectorInput) []Hack {
	if !in.priceable() || in.ReturnDate == "" {
		return nil
	}

	originCity := cityFromCode(in.Origin)
	destCity := cityFromCode(in.Destination)
	currency := in.target()
	groundOpts := in.groundScope()
	groundOpts.Currency = currency

	var hacks []Hack

	// Direction 1: fly out, return by ground. A failed search leaves its leg,
	// and so the total, without a price.
	owOut, _ := returnSplitFlightSearch(ctx, in.Origin, in.Destination, in.Date, in.searchOptions(""))
	owOutPrice, _ := cheapestFlightPriceInTarget(ctx, owOut, currency)
	if in.saves(owOutPrice, 50) {
		back, _ := returnSplitGroundSearch(ctx, destCity, originCity, in.ReturnDate, groundOpts)
		if bestRoute := cheapestLiveRoute(ctx, back, currency); bestRoute != nil {
			if price := in.total([]float64{owOutPrice}, []float64{bestRoute.price}); in.saves(price, 50) {
				fare, who := in.groundFare(bestRoute.price)
				hacks = append(hacks, Hack{
					Type:     "multimodal_return_split",
					Title:    fmt.Sprintf("Fly out, return by %s", bestRoute.routeType),
					Currency: currency,
					Price:    price,
					Description: fmt.Sprintf(
						"One-way flight %s→%s (%.0f %s) + %s return %s→%s (%.0f %s%s)%s = %.0f %s in total; the round trip is %.0f.",
						in.Origin, in.Destination, owOutPrice, currency,
						bestRoute.routeType, bestRoute.depCity, bestRoute.arrCity, fare, currency, who,
						bestRoute.overnightNote(), price, currency, in.NaivePrice,
					),
					Risks: []string{
						"Two separate bookings — no through-check protection",
						"Ground return adds travel time; may be less comfortable than flying",
						"Check ground transport availability on your exact return date",
					},
					Steps: []string{
						fmt.Sprintf("Book one-way flight %s→%s on %s (%s %.0f)", in.Origin, in.Destination, in.Date, currency, owOutPrice),
						fmt.Sprintf("Book %s return %s→%s on %s (%s %.0f%s)", bestRoute.routeType, bestRoute.depCity, bestRoute.arrCity, in.ReturnDate, currency, fare, strings.TrimSuffix(who, " per person")),
						fmt.Sprintf("Return journey: %s", bestRoute.bookingURL),
					},
					Citations: []string{
						googleFlightsURL(in.Destination, in.Origin, in.Date),
						bestRoute.bookingURL,
					},
				})
			}
		}
	}

	// Direction 2: take ground out, fly back.
	owRet, _ := returnSplitFlightSearch(ctx, in.Destination, in.Origin, in.ReturnDate, in.searchOptions(""))
	owRetPrice, _ := cheapestFlightPriceInTarget(ctx, owRet, currency)
	if in.saves(owRetPrice, 50) {
		out, _ := returnSplitGroundSearch(ctx, originCity, destCity, in.Date, groundOpts)
		if bestRoute := cheapestLiveRoute(ctx, out, currency); bestRoute != nil {
			if price := in.total([]float64{owRetPrice}, []float64{bestRoute.price}); in.saves(price, 50) {
				fare, who := in.groundFare(bestRoute.price)
				hacks = append(hacks, Hack{
					Type:     "multimodal_return_split",
					Title:    fmt.Sprintf("Ground out%s, fly back", bestRoute.overnightNote()),
					Currency: currency,
					Price:    price,
					Description: fmt.Sprintf(
						"%s outbound %s→%s (%.0f %s%s)%s + one-way flight %s→%s (%.0f %s) = %.0f %s in total; the round trip is %.0f.",
						bestRoute.routeType, bestRoute.depCity, bestRoute.arrCity, fare, currency, who,
						bestRoute.overnightNote(),
						in.Destination, in.Origin, owRetPrice, currency,
						price, currency, in.NaivePrice,
					),
					Risks: []string{
						"Two separate bookings — no through-check protection",
						"Ground outbound adds travel time; plan around departure time",
						"One-way flight fares can be higher than a round-trip component",
					},
					Steps: []string{
						fmt.Sprintf("Book %s outbound %s→%s on %s (%s %.0f%s)", bestRoute.routeType, bestRoute.depCity, bestRoute.arrCity, in.Date, currency, fare, strings.TrimSuffix(who, " per person")),
						fmt.Sprintf("Book one-way flight %s→%s on %s (%s %.0f)", in.Destination, in.Origin, in.ReturnDate, currency, owRetPrice),
						fmt.Sprintf("Outbound booking: %s", bestRoute.bookingURL),
					},
					Citations: []string{
						bestRoute.bookingURL,
						googleFlightsURL(in.Origin, in.Destination, in.ReturnDate),
					},
				})
			}
		}
	}

	return hacks
}

// cheapestLiveRoute returns the cheapest route with a live fare, its price in
// target. An estimate is not a quote.
func cheapestLiveRoute(ctx context.Context, found *models.GroundSearchResult, target string) *groundRoute {
	if found == nil || !found.Success {
		return nil
	}
	var best *groundRoute
	for _, r := range found.Routes {
		price, ok := convertCurrency(ctx, r.Price, r.Currency, target)
		if !ok || r.PriceProvenance != models.PriceLive || (best != nil && price >= best.price) {
			continue
		}
		best = &groundRoute{
			provider: r.Provider, routeType: r.Type, price: price, currency: target,
			depCity: r.Departure.City, arrCity: r.Arrival.City,
			depTime: r.Departure.Time, arrTime: r.Arrival.Time, bookingURL: r.BookingURL,
		}
	}
	return best
}

func (r *groundRoute) overnightNote() string {
	if !isOvernightRoute(r.depTime, r.arrTime) {
		return ""
	}
	return fmt.Sprintf(" (overnight %s, also skips a hotel night)", r.routeType)
}
