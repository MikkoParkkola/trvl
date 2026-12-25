package hacks

import (
	"cmp"
	"context"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/MikkoParkkola/trvl/internal/flights"
	"github.com/MikkoParkkola/trvl/internal/ground"
	"github.com/MikkoParkkola/trvl/internal/models"
)

// minConnection is the least time between two separately booked legs.
const minConnection = 3 * time.Hour

// target is the requested currency in upper case; every price is stated in it.
func (in *DetectorInput) target() string {
	return cmp.Or(strings.ToUpper(strings.TrimSpace(in.currency())), "EUR")
}

// party is how many people travel.
func (in *DetectorInput) party() int { return max(1, cmp.Or(in.Search.Adults, in.Passengers)) }

// checkedBag reports a bag that would travel on to the ticket's last stop.
func (in *DetectorInput) checkedBag() bool {
	return in.Search.CheckedBags > 0 || in.Search.RequireCheckedBag
}

// priceable reports whether there is a trip and a fare to compare with.
func (in *DetectorInput) priceable() bool {
	return in.valid() && in.Date != "" && isMoney(in.NaivePrice)
}

// searchOptions is the user's own search with exact dates: same people, bags,
// cabin and airlines. Detectors change only the route and the dates.
func (in *DetectorInput) searchOptions(returnDate string) flights.SearchOptions {
	opts := in.Search
	opts.ReturnDate = returnDate
	opts.DepartureFlexDays, opts.ReturnFlexDays = 0, 0
	opts.Adults, opts.Currency = in.party(), in.target()
	if in.SearchOverride != nil {
		opts.SearchOverride = in.SearchOverride
	}
	return opts
}

// searchFlights is the one way a detector searches flights; nil on an error.
func (in *DetectorInput) searchFlights(ctx context.Context, from, to, date, returnDate string) *models.FlightSearchResult {
	r, err := flights.SearchFlights(ctx, from, to, date, in.searchOptions(returnDate))
	if err != nil {
		return nil
	}
	return r
}

// fare is the cheapest fare for the whole party in the target currency, or 0.
func (in *DetectorInput) fare(ctx context.Context, from, to, date, returnDate string) float64 {
	price, _ := cheapestFlightPriceInTarget(ctx, in.searchFlights(ctx, from, to, date, returnDate), in.target())
	return price
}

// total is what the whole trip costs the whole party, to the cent: flight fares
// cover the party, ground fares are per person. It is 0 when any part has no
// fare, which leaves the hack without a price.
func (in *DetectorInput) total(flightFares, groundFares []float64) float64 {
	sum := 0.0
	for _, p := range flightFares {
		if !isMoney(p) {
			return 0
		}
		sum += p
	}
	for _, p := range groundFares {
		if !isMoney(p) {
			return 0
		}
		sum += p * float64(in.party())
	}
	return roundCents(sum)
}

// groundFare is what the party pays for a ground leg and the words that say so,
// so the parts in a text add up to its total.
func (in *DetectorInput) groundFare(each float64) (amount float64, who string) {
	if in.party() == 1 {
		return each, " per person"
	}
	return in.total(nil, []float64{each}), fmt.Sprintf(" for all %d travellers", in.party())
}

func roundCents(v float64) float64 { return math.Round(v*100) / 100 }

// saves reports whether price is a real price at least min below the baseline.
func (in *DetectorInput) saves(price, min float64) bool {
	return isMoney(price) && isMoney(in.NaivePrice) && in.NaivePrice-price >= min
}

// settle is the one place where a saving is made: the user's fare minus the
// price of the other trip. A hack without a price is a tip and saves nothing;
// one whose price is not below the user's fare, or not comparable, is dropped.
func settle(in DetectorInput, found []Hack) []Hack {
	target := in.target()
	var out []Hack
	for _, h := range found {
		h.Savings = 0
		if h.Price != 0 {
			// Only EUR, the default, may be left unlabelled.
			cur := cmp.Or(strings.ToUpper(strings.TrimSpace(h.Currency)), "EUR")
			if cur != target || !isMoney(h.Price) || !isMoney(in.NaivePrice) || h.Price >= in.NaivePrice {
				continue
			}
			h.Savings = roundCents(in.NaivePrice - h.Price)
		}
		out = append(out, h)
	}
	return out
}

// oneWay wraps a detector that prices the outbound trip only: next to a return
// fare its price would leave the way back out.
func oneWay(fn detectFn) detectFn {
	return func(ctx context.Context, in DetectorInput) []Hack {
		if in.ReturnDate != "" {
			return nil
		}
		return fn(ctx, in)
	}
}

// baseline is the cheapest fare in r, or 0 when some fare cannot be converted:
// that one may be the cheapest, and a saving on a dearer fare would be false.
func (in *DetectorInput) baseline(ctx context.Context, r *models.FlightSearchResult) float64 {
	if r == nil {
		return 0
	}
	for _, f := range r.Flights {
		if _, ok := convertCurrency(ctx, f.Price, f.Currency, in.target()); f.Price > 0 && !ok {
			return 0
		}
	}
	price, _ := cheapestFlightPriceInTarget(ctx, r, in.target())
	return price
}

// findBaseline searches what the user would pay when the caller did not say. It
// reports false when time ran out. The search runs beside the wait because a
// provider may ignore ctx, and DetectAll has to answer by its deadline.
func (in *DetectorInput) findBaseline(ctx context.Context) bool {
	if in.NaivePrice != 0 || in.search != flightSearch || !in.valid() || in.Date == "" {
		return true
	}
	ctx, cancel := context.WithTimeout(ctx, currentDetectorTimeout())
	defer cancel()
	found, req := make(chan float64, 1), *in
	go func() {
		found <- req.baseline(ctx, req.searchFlights(ctx, req.Origin, req.Destination, req.Date, req.ReturnDate))
	}()
	select {
	case in.NaivePrice = <-found:
		return ctx.Err() == nil
	case <-ctx.Done():
		return false
	}
}

// tripLeg is one priced leg. Times are local wall-clock times; zero = unknown.
type tripLeg struct {
	price    float64 // in the target currency; per person when ground
	ground   bool
	dep, arr time.Time
}

// date is the day the leg leaves.
func (l tripLeg) date() string { return l.dep.Format("2006-01-02") }

// localTime reads a local time. A UTC stamp does not say the local hour, so it
// counts as unknown.
func localTime(s string) time.Time {
	t, err := parseDatetime(s)
	if err != nil || strings.HasSuffix(s, "Z") {
		return time.Time{}
	}
	return time.Date(t.Year(), t.Month(), t.Day(), t.Hour(), t.Minute(), t.Second(), 0, time.UTC)
}

// flightLegs returns every priced flight that has leg data.
func (in *DetectorInput) flightLegs(ctx context.Context, from, to, date string) []tripLeg {
	r := in.searchFlights(ctx, from, to, date, "")
	if r == nil || !r.Success {
		return nil
	}
	var out []tripLeg
	for _, f := range r.Flights {
		price, ok := convertCurrency(ctx, f.Price, f.Currency, in.target())
		if !ok || len(f.Legs) == 0 {
			continue
		}
		out = append(out, tripLeg{price: price, dep: localTime(f.Legs[0].DepartureTime), arr: localTime(f.Legs[len(f.Legs)-1].ArrivalTime)})
	}
	return out
}

// groundLegs returns every ground route with a live fare that converts into the
// target currency. An estimate is never returned.
func (in *DetectorInput) groundLegs(ctx context.Context, from, to, date, groundType string) []tripLeg {
	opts := in.groundScope()
	opts.Currency, opts.Type = in.target(), groundType
	r, err := ground.SearchByName(ctx, from, to, date, opts)
	if err != nil || r == nil || !r.Success {
		return nil
	}
	var out []tripLeg
	for _, g := range r.Routes {
		if g.PriceProvenance != models.PriceLive {
			continue
		}
		if price, ok := convertCurrency(ctx, g.Price, g.Currency, in.target()); ok {
			out = append(out, tripLeg{price: price, ground: true, dep: localTime(g.Departure.Time), arr: localTime(g.Arrival.Time)})
		}
	}
	return out
}

// connect finds the cheapest pair in which the second leg leaves at least
// minConnection after the first arrives, searching second legs on the day that
// is, which is the next one after a late arrival. The price is 0 when no pair
// connects.
func (in *DetectorInput) connect(first []tripLeg, second func(date string) []tripLeg) (a, b tripLeg, price float64) {
	byDate := map[string][]tripLeg{}
	for _, l := range first {
		if !l.arr.IsZero() {
			day := l.arr.Add(minConnection).Format("2006-01-02")
			byDate[day] = append(byDate[day], l)
		}
	}
	for day, firsts := range byDate {
		for _, s := range second(day) {
			for _, f := range firsts {
				if s.dep.Before(f.arr.Add(minConnection)) {
					continue // too tight, or no departure time
				}
				if p := in.legTotal(f, s); isMoney(p) && (price == 0 || p < price) {
					a, b, price = f, s, p
				}
			}
		}
	}
	return a, b, price
}

func (in *DetectorInput) legTotal(legs ...tripLeg) float64 {
	var fl, gr []float64
	for _, l := range legs {
		if l.ground {
			gr = append(gr, l.price)
		} else {
			fl = append(fl, l.price)
		}
	}
	return in.total(fl, gr)
}

// groundThenFly prices ground transport to another airport plus a connecting
// flight from there to the user's destination.
func (in *DetectorInput) groundThenFly(ctx context.Context, fromCity, toCity, groundType, airport string) (g, f tripLeg, price float64) {
	return in.connect(in.groundLegs(ctx, fromCity, toCity, in.Date, groundType), func(day string) []tripLeg {
		return in.flightLegs(ctx, airport, in.Destination, day)
	})
}
