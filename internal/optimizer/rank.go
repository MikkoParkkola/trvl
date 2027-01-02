package optimizer

import (
	"cmp"
	"context"
	"math"
	"sort"
	"strings"
	"time"

	"github.com/MikkoParkkola/trvl/internal/baggage"
	"github.com/MikkoParkkola/trvl/internal/destinations"
	"github.com/MikkoParkkola/trvl/internal/flights"
	"github.com/MikkoParkkola/trvl/internal/hacks"
	"github.com/MikkoParkkola/trvl/internal/models"
)

// Variables so tests convert without the live rates.
var (
	convertCurrency = destinations.ConvertCurrency
	allInCostIn     = flights.AllInCostIn
)

// These end the strategy of a flight whose bag fee has no rate, whose airline's
// bag rules are not known, whose bag fee is a typical one, or whose free bag was
// not confirmed. All start with bagNote.
const (
	bagNote       = " (bag"
	bagFeeNote    = " (bag fee not included: "
	bagFeeLeftOut = bagFeeNote + "no exchange rate)"
	bagFeeUnknown = bagFeeNote + "airline's bag rules not known)"

	bagFeeEstimated = " (bag fee estimated)"
	bagUnconfirmed  = " (bags included, not confirmed)"
)

// dearestBagAirline is the airline with the highest known fee for these bags,
// or "" when no airline charges for them.
func dearestBagAirline(needChecked, needCarryOn bool) string {
	code, most := "", 1.0
	for _, a := range baggage.All() {
		if cost, _ := baggage.AllInCost(1, a.Code, baggage.FareBags{}, needChecked, needCarryOn, nil); cost > most {
			code, most = a.Code, cost
		}
	}
	return code
}

// priceCandidate computes all-in cost for a searched candidate.
func priceCandidate(ctx context.Context, c *candidate, input OptimizeInput) {
	guests := float64(max(input.Guests, 1))
	// Ground costs come from tables, in euros for one traveller; flight fares
	// are the party's total. ground makes them alike: the party's total in the
	// candidate's currency. Without a rate the candidate stays unpriced, which
	// drops it from the ranking.
	ground := func(eur float64) (float64, bool) {
		if eur == 0 {
			return 0, true
		}
		total, got := convertCurrency(ctx, eur*guests, "EUR", strings.ToUpper(c.currency))
		return total, got != "" && strings.EqualFold(got, c.currency)
	}

	// Pre-priced candidates (rail, ferry) already have baseCost set.
	// No bag fees for ground transport.
	if c.prePriced {
		c.currency = strings.ToUpper(c.currency)
		base, baseOK := ground(c.baseCost)
		transfer, transferOK := ground(c.transferCost)
		if baseOK && transferOK {
			c.baseCost, c.transferCost = base, transfer
			c.allInCost = base + transfer
		}
		return
	}

	if c.via != "" {
		c.flights = hacks.FlightsStoppingAt(c.flights, c.via)
	}
	if len(c.flights) == 0 {
		return
	}

	ffStatuses := convertFFStatuses(input.FFStatuses)
	needCarryOn := !input.CarryOnOnly
	allInWith := func(f models.FlightResult, airlineCode string, bags baggage.FareBags, statuses []baggage.FFStatus) (float64, string, bool) {
		return allInCostIn(ctx, f.Price, f.Currency, airlineCode, bags, input.NeedCheckedBag, needCarryOn, statuses, int(guests))
	}

	// unknownFee is the most the bags could add to a flight whose fare does not
	// state them all and whose airline has no rules: the highest known fee. It is
	// not rated when that fee has no exchange rate.
	bagAirline := func(f models.FlightResult) string {
		return dearerBagAirline(f, input.NeedCheckedBag, needCarryOn, ffStatuses)
	}
	dearest := dearestBagAirline(input.NeedCheckedBag, needCarryOn)
	unknownFee := func(f models.FlightResult) (fee float64, unknown, rated bool) {
		if _, known := baggage.Get(bagAirline(f)); known || dearest == "" || flights.BagsOf(f).States(input.NeedCheckedBag, needCarryOn) {
			return 0, false, true
		}
		most, _, ok := allInWith(f, dearest, flights.BagsOf(f), nil)
		if !ok {
			return 0, true, false
		}
		return most - f.Price, true, true
	}

	// The cheapest flight with the bags the traveller needs: a dearer fare that
	// includes them can cost less in all. An unknown fee counts as the highest
	// known one. A fare whose bag fee has no rate counts only when every fare
	// lacks one.
	var bestFlight models.FlightResult
	var bestCost float64
	var bestRated bool
	for _, f := range c.flights {
		if f.Price <= 0 {
			continue
		}
		cost, _, rated := allInWith(f, bagAirline(f), flights.BagsOf(f), ffStatuses)
		if !rated {
			cost = f.Price
		}
		fee, _, feeRated := unknownFee(f)
		cost, rated = cost+fee, rated && feeRated
		if bestFlight.Price <= 0 || (rated && !bestRated) || (rated == bestRated && cost < bestCost) {
			bestFlight, bestCost, bestRated = f, cost, rated
		}
	}
	if bestFlight.Price <= 0 {
		return
	}

	c.flights = []models.FlightResult{bestFlight} // the option shows the flight priced here
	c.baseCost = bestFlight.Price
	c.currency = bestFlight.Currency
	transfer, ok := ground(c.transferCost)
	if !ok {
		return
	}
	c.transferCost = transfer

	// Check for error fare / flash sale: the limits are in euros for one
	// traveller, the fare is the total for all guests. Without a rate there is
	// nothing to judge.
	eur, got := convertCurrency(ctx, c.baseCost/guests, strings.ToUpper(c.currency), "EUR")
	if c.currency != "" && got == "EUR" {
		if hackType, ok := hacks.CheckErrorFare(c.origin, c.dest, eur, c.returnDate != ""); ok {
			c.hackTypes = append(c.hackTypes, hackType)
		}
	}

	// Compute baggage costs via AllInCostIn.
	airlineCode, fareBags := bagAirline(bestFlight), flights.BagsOf(bestFlight)
	allIn, breakdown, rated := allInWith(bestFlight, airlineCode, fareBags, ffStatuses)
	switch {
	case !rated:
		allIn = bestFlight.Price
		c.strategy += bagFeeLeftOut
	case strings.Contains(breakdown, baggage.Estimate):
		c.strategy += bagFeeEstimated
	case strings.Contains(breakdown, baggage.NotConfirmed):
		c.strategy += bagUnconfirmed
	}
	if fee, unknown, _ := unknownFee(bestFlight); unknown {
		c.strategy += bagFeeUnknown
		c.unknownBagFee = fee
	}

	c.bagCost = allIn - bestFlight.Price
	if c.bagCost < 0 {
		c.bagCost = 0
	}

	// FF savings: difference between cost without FF and cost with FF.
	if without, _, ok := allInWith(bestFlight, airlineCode, fareBags, nil); ok && rated && without > allIn {
		c.ffSavings = without - allIn
	}

	// All-in = base + bags + transfer cost. The FF benefit is already in allIn.
	c.allInCost = allIn + c.transferCost
}

// dearerBagAirline is the airline whose bag rules price the fare: the first of
// each way, and every one on separate tickets. Of several it is the dearest to
// this traveller, or the first without known rules.
func dearerBagAirline(f models.FlightResult, needChecked, needCarryOn bool, statuses []baggage.FFStatus) string {
	best, most := "", 0.0
	for i, l := range f.Legs {
		if i > 0 && (l.AirlineCode == "" || (!f.SelfConnect && l.Direction == f.Legs[i-1].Direction)) {
			continue
		}
		if _, known := baggage.Get(l.AirlineCode); !known {
			return l.AirlineCode
		}
		if cost, _ := baggage.AllInCost(f.Price, l.AirlineCode, flights.BagsOf(f), needChecked, needCarryOn, statuses); cost > most {
			best, most = l.AirlineCode, cost
		}
	}
	return best
}

// oneWay is the first airline of one direction, by name or else code, and its
// minutes with the changes; 0 when a flight does not say how long it takes.
func oneWay(f models.FlightResult, inbound bool) (airline string, minutes int) {
	told, first := true, true
	for _, l := range f.Legs {
		if (l.Direction == "inbound") != inbound {
			continue
		}
		if first { // its layover, when set, is the stay
			airline, first = cmp.Or(l.Airline, l.AirlineCode), false
		} else {
			minutes += l.LayoverMinutes
		}
		told = told && l.Duration > 0
		minutes += l.Duration
	}
	if !told {
		minutes = 0
	}
	return airline, minutes
}

// landingDay is the day the fare's last flight in that direction lands, or the
// day it leaves when the fare does not say.
func landingDay(c *candidate, inbound bool, leaves string) string {
	if len(c.flights) == 0 {
		return leaves
	}
	day := leaves
	for _, l := range cheapestFlight(c.flights).Legs {
		if (l.Direction == "inbound") == inbound && len(l.ArrivalTime) >= len(time.DateOnly) {
			day = l.ArrivalTime[:len(time.DateOnly)]
		}
	}
	return day
}

// rankCandidates sorts by all-in cost and returns the top N options.
func rankCandidates(candidates []*candidate, input OptimizeInput) *OptimizeResult {
	// Filter to only searched + priced candidates.
	var priced []*candidate
	for _, c := range candidates {
		if c.searched && c.allInCost > 0 {
			priced = append(priced, c)
		}
	}

	if len(priced) == 0 {
		return &OptimizeResult{
			Error: "no results found for any candidate strategy",
		}
	}

	// Identify baseline (the direct booking candidate) to determine the
	// reference currency for cross-candidate comparison. It goes by its name: a
	// cheap direct fare carries an error-fare label like any other. When it has
	// no price, the first option without a label stands in.
	var baseline *candidate
	for _, c := range priced {
		if name, _, _ := strings.Cut(c.strategy, bagNote); name == baselineStrategy {
			baseline = c
			break
		}
		if baseline == nil && len(c.hackTypes) == 0 {
			baseline = c
		}
	}

	// Determine the reference currency from the baseline (or the most common
	// currency). Candidates in a different currency can't be compared by raw
	// cost, so they sort after same-currency candidates.
	refCurrency := input.Currency
	if baseline != nil && baseline.currency != "" {
		refCurrency = baseline.currency
	}

	// Sort: same-currency candidates by all-in cost first, then cross-currency.
	// A fare whose bag fee is not known counts with the highest known fee.
	sort.SliceStable(priced, func(i, j int) bool {
		iMatch := strings.EqualFold(priced[i].currency, refCurrency)
		jMatch := strings.EqualFold(priced[j].currency, refCurrency)
		if iMatch != jMatch {
			return iMatch // same-currency sorts before cross-currency
		}
		return priced[i].allInCost+priced[i].unknownBagFee < priced[j].allInCost+priced[j].unknownBagFee
	})

	n := input.MaxResults
	if n > len(priced) {
		n = len(priced)
	}

	result := &OptimizeResult{
		Success: true,
		Options: make([]BookingOption, n),
	}

	for i := 0; i < n; i++ {
		c := priced[i]
		opt := candidateToOption(c, i+1, input)

		// Compute savings vs baseline (only when currencies match).
		if baseline != nil && baseline.allInCost > 0 &&
			strings.EqualFold(c.currency, baseline.currency) {
			// When one of the two has an unknown bag fee, only a certain
			// difference is shown: the saving left if this option's fee is the
			// highest, or the loss left if the baseline's is. When both have
			// one, the fares are compared and both options say what is missing.
			saving := baseline.allInCost - opt.AllInCost - max(c.unknownBagFee-baseline.unknownBagFee, 0)
			if saving < 0 {
				saving = min(saving+max(baseline.unknownBagFee-c.unknownBagFee, 0), 0)
			}
			opt.SavingsVsBaseline = math.Round(saving)
		}

		result.Options[i] = opt
	}

	// Set baseline if it was found and priced.
	if baseline != nil {
		bl := candidateToOption(baseline, 0, input)
		result.Baseline = &bl
	}

	return result
}

// wayBackNote says why the return shows no price.
const wayBackNote = "Way back: in the price of the way out"

// candidateToOption converts an internal candidate to the public BookingOption.
func candidateToOption(c *candidate, rank int, input OptimizeInput) BookingOption {
	var legs []Leg

	// transfer adds the ground leg of one end, when it costs something: its part
	// of the whole, which is by now the party's total in the option's currency.
	paid := math.Round(c.transferCost) // as the total shows it
	whole := c.ground[0] + c.ground[1] + c.ground[2] + c.ground[3]
	transfer := func(end int, from, to, day, notes string) {
		if c.ground[end] > 0 {
			legs = append(legs, Leg{Type: "ground", From: from, To: to, Date: day,
				Price: paid * c.ground[end] / whole, Currency: c.currency, Notes: notes})
		}
	}
	home, there := strings.ToUpper(input.Origin), strings.ToUpper(input.Destination)
	transfer(0, home, c.origin, c.departDate, "Ground transfer")
	var flown trip
	if len(c.flights) > 0 {
		// A fare that does not tell its two ways apart names no airport.
		if t, ok := tripOf(cheapestFlight(c.flights)); ok && (t.back != "") == (c.returnDate != "") {
			flown = t
		}
	}

	// Add outbound leg: ground for pre-priced, flight otherwise.
	if c.prePriced {
		legs = append(legs, Leg{
			Type:     "ground",
			From:     c.origin,
			To:       c.dest,
			Date:     c.departDate,
			Price:    c.baseCost,
			Currency: c.currency,
			Notes:    c.strategy,
		})
	} else if len(c.flights) > 0 {
		best := cheapestFlight(c.flights)
		airline, duration := oneWay(best, false)
		if c.returnDate == "" {
			duration = best.Duration
		}
		notes := strings.Join(best.Warnings, " ")
		legs = append(legs, Leg{
			Type:     "flight",
			From:     airportOf(c.origin, flown.from),
			To:       airportOf(c.dest, flown.to),
			Date:     c.departDate,
			Price:    best.Price,
			Currency: best.Currency,
			Airline:  airline,
			Duration: duration,
			Notes:    notes,
		})
	}

	transfer(1, c.dest, there, landingDay(c, false, c.departDate), "Ground transfer to final destination")

	// The way back. Its flight has no price of its own: the outbound's is the
	// whole fare.
	if c.returnDate != "" {
		from, to, day := c.wayBack()
		transfer(2, there, from, day, "Ground transfer")
		if c.prePriced {
			legs = append(legs, Leg{Type: "ground", From: from, To: to, Date: day, Currency: c.currency, Notes: wayBackNote})
		} else if len(c.flights) > 0 {
			airline, duration := oneWay(cheapestFlight(c.flights), true)
			legs = append(legs, Leg{Type: "flight", From: airportOf(from, flown.backFrom), To: airportOf(to, flown.backTo), Date: day, Currency: c.currency, Airline: airline, Duration: duration, Notes: wayBackNote})
		}
		transfer(3, to, home, landingDay(c, true, day), "Ground transfer")
	}

	return BookingOption{
		Rank:         rank,
		Strategy:     c.strategy,
		Legs:         legs,
		BaseCost:     math.Round(c.baseCost),
		BagCost:      math.Round(c.bagCost),
		FFSavings:    math.Round(c.ffSavings),
		TransferCost: math.Round(c.transferCost),
		AllInCost:    math.Round(c.allInCost),
		Currency:     c.currency,
		HacksApplied: append([]string(nil), c.hackTypes...),
	}
}

// airportOf is the airport a fare uses where a city code (LON) was asked.
func airportOf(asked, flown string) string {
	if flown != "" && models.MetroAirports(asked) != nil {
		return flown
	}
	return asked
}

// cheapestFlight returns the flight with the lowest positive price.
func cheapestFlight(flts []models.FlightResult) models.FlightResult {
	best := flts[0]
	for _, f := range flts[1:] {
		if f.Price > 0 && (best.Price <= 0 || f.Price < best.Price) {
			best = f
		}
	}
	return best
}

// convertFFStatuses converts optimizer FFStatus to baggage.FFStatus.
func convertFFStatuses(statuses []FFStatus) []baggage.FFStatus {
	out := make([]baggage.FFStatus, len(statuses))
	for i, s := range statuses {
		out[i] = baggage.FFStatus{
			Alliance: s.Alliance,
			Tier:     s.Tier,
		}
	}
	return out
}
