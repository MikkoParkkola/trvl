package flights

import (
	"context"
	"strings"

	"github.com/MikkoParkkola/trvl/internal/models"
)

// SearchKiwiAnyDates asks Kiwi once for the trip between any of the origins and
// any of the destinations, each date moved by up to flex days (at most three) on
// its own. An empty ret asks one way. Kiwi answers with its cheapest few fares,
// so a date or an airport it does not name is not known to have none.
//
// Left out are fares in another currency than asked, returns that leave before
// the outbound lands, and separate tickets with a change too short to rely on.
// ctx must come from WithDateSweep: its stop list holds Kiwi back once it refused.
func SearchKiwiAnyDates(ctx context.Context, origins, dests []string, depart, ret string, flex int, opts SearchOptions) ([]models.FlightResult, error) {
	stops := stopsOf(ctx)
	if _, stopped := stops.stopped("kiwi"); stopped || flightBreaker.Tripped("kiwi") {
		return nil, nil
	}
	currency := RankingCurrency(opts)
	opts.ReturnDate, opts.DepartureFlexDays, opts.ReturnFlexDays = ret, flex, flex
	found, err := SearchKiwiFlights(ctx, strings.Join(origins, ","), strings.Join(dests, ","), depart, currency, opts)
	if err != nil {
		stops.note(kiwiFailed(err).status)
		return nil, err
	}
	kept := found[:0]
	for _, f := range found {
		if f.Price > 0 && strings.EqualFold(f.Currency, currency) && makeable(f) {
			kept = append(kept, f)
		}
	}
	return kept, nil
}

// makeable reports a trip whose return leaves after the outbound lands and, on
// separate tickets, whose every change is long enough.
func makeable(f models.FlightResult) bool {
	landed := ""
	for _, l := range f.Legs {
		if l.Direction == "inbound" {
			if landed == "" || l.DepartureTime <= landed {
				return false
			}
			break
		}
		landed = l.ArrivalTime
	}
	return len(f.Legs) > 0 && (!f.SelfConnect || shortChangeWarning(f.Legs) == "")
}
