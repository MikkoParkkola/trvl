package flights

import (
	"context"
	"strings"
	"time"

	"github.com/MikkoParkkola/trvl/internal/models"
)

// SearchKiwiAnyDates asks Kiwi once for the trip between any of the origins and
// any of the destinations, each date moved by up to flex days (at most three) on
// its own. An empty ret asks one way. Kiwi answers with its cheapest few fares,
// so a date or an airport it does not name is not known to have none.
//
// No change between separate tickets is asked for; the way back can still be a
// ticket of its own. Left out are fares in another currency
// than asked and trips nobody can make: see makeable.
// ctx must come from WithDateSweep: its stop list holds Kiwi back once it refused.
func SearchKiwiAnyDates(ctx context.Context, origins, dests []string, depart, ret string, flex int, opts SearchOptions) ([]models.FlightResult, error) {
	stops := stopsOf(ctx)
	if _, stopped := stops.stopped("kiwi"); stopped || flightBreaker.Tripped("kiwi") {
		return nil, nil
	}
	currency := RankingCurrency(opts)
	opts.ReturnDate, opts.DepartureFlexDays, opts.ReturnFlexDays = ret, flex, flex
	opts.kiwiOneTicket = true
	found, err := SearchKiwiFlights(ctx, strings.Join(origins, ","), strings.Join(dests, ","), depart, currency, opts)
	if err != nil {
		stops.note(kiwiFailed(err).status)
		return nil, err
	}
	kept := found[:0]
	for _, f := range found {
		// trvl reads any change at Kiwi as separate tickets; those were excluded.
		f.SelfConnect, f.Warnings = false, nil
		if f.Price > 0 && strings.EqualFold(f.Currency, currency) && makeable(f) {
			kept = append(kept, f)
		}
	}
	return kept, nil
}

// makeable reports a trip that keeps the rules of every other fare, leaves three
// hours for a change on separate tickets or to another airport and before the
// return, and a night when the return leaves from another airport. A time that cannot be read fails.
//
// ponytail: a night covers every ground transfer in the airport tables; their
// minutes would allow a same-day return.
func makeable(f models.FlightResult) bool {
	if len(f.Legs) == 0 || implausibleReason(f, "", "", "") != "" {
		return false
	}
	for i, l := range f.Legs[1:] {
		before := f.Legs[i]
		landed, _, ok1 := legClock(before.ArrivalTime)
		leaves, _, ok2 := legClock(l.DepartureTime)
		if !ok1 || !ok2 || !leaves.After(landed) {
			return false
		}
		turn := l.Direction != before.Direction
		moves := l.DepartureAirport.Code != before.ArrivalAirport.Code
		if (turn || moves || f.SelfConnect) && leaves.Sub(landed) < shortChangeMinutes*time.Minute {
			return false
		}
		if turn && moves && legLocalDate(l.DepartureTime) <= legLocalDate(before.ArrivalTime) {
			return false
		}
	}
	return true
}
