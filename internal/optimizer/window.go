package optimizer

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/MikkoParkkola/trvl/internal/flights"
	"github.com/MikkoParkkola/trvl/internal/hacks"
	"github.com/MikkoParkkola/trvl/internal/models"
)

// Kiwi answers every pair of days around the asked dates in one request, and
// several airports at each end. So two requests weigh dates and airports
// together (MIK-11663): one for the asked airports, one with the nearby ones.
// Apart, because Kiwi names its cheapest fares only and a cheap nearby airport
// would fill the whole answer.

// searchAnyDates is the wide search; tests replace it.
var searchAnyDates = flights.SearchKiwiAnyDates

const (
	windowDays = 3 // the most Kiwi takes either side of a date
	windowRoom = 15 * time.Second
)

// trip names one journey: the airports and days of both ways.
type trip struct{ from, to, out, backFrom, backTo, back string }

func (c *candidate) trip() trip {
	t := trip{from: c.origin, to: c.dest, out: c.departDate}
	if c.returnDate != "" {
		t.backFrom, t.backTo, t.back = c.wayBack()
	}
	return t
}

// wayBack is where and when the return flies; by default the outbound reversed.
func (c *candidate) wayBack() (from, to, day string) {
	from, to = c.dest, c.origin
	if c.backFrom != "" {
		from, to = c.backFrom, c.backTo
	}
	return from, to, c.returnDate
}

// nearby is an airport that can stand in for the asked one, and what it costs
// one traveller to get there.
type nearby struct {
	city string
	cost float64
}

// windowAsks lists the wide requests to send: the airports of each end.
func windowAsks(input OptimizeInput, origins, dests map[string]nearby) (asks [][2][]string) {
	home, there := strings.ToUpper(input.Origin), strings.ToUpper(input.Destination)
	if input.ReturnDate != "" { // one way, the range search asks Kiwi for the same days
		asks = append(asks, [2][]string{{home}, {there}})
	}
	if len(origins)+len(dests) > 0 {
		asks = append(asks, [2][]string{withNearby(home, origins), withNearby(there, dests)})
	}
	return asks
}

// windowSearches sends the wide requests and returns their fares. A failed one
// adds its reason to the note.
func windowSearches(ctx context.Context, input OptimizeInput, asks [][2][]string) (found []models.FlightResult, note string) {
	ctx, cancel := context.WithTimeout(ctx, windowRoom)
	defer cancel()
	var (
		mu      sync.Mutex
		wg      sync.WaitGroup
		answers = make([][]models.FlightResult, len(asks))
	)
	for i, ask := range asks {
		wg.Go(func() {
			fares, err := searchAnyDates(ctx, ask[0], ask[1], input.DepartDate, input.ReturnDate, min(input.FlexDays, windowDays), flights.SearchOptions{
				SortBy: models.SortCheapest, Adults: input.Guests, Currency: input.Currency,
			})
			mu.Lock()
			defer mu.Unlock()
			if err != nil && note == "" { // one reason is enough
				note = "other dates and nearby airports were not all searched: " + err.Error()
			}
			answers[i] = fares
		})
	}
	wg.Wait()
	return slices.Concat(answers...), note
}

func withNearby(asked string, near map[string]nearby) []string {
	return append([]string{asked}, slices.Sorted(maps.Keys(near))...)
}

// nearbyAirports are the tables' stand-ins for the asked airports.
func nearbyAirports(input OptimizeInput) (origins, dests map[string]nearby) {
	home, there := strings.ToUpper(input.Origin), strings.ToUpper(input.Destination)
	origins, dests = map[string]nearby{}, map[string]nearby{}
	for _, a := range hacks.NearbyAirports(home) {
		if a.IATA != there {
			origins[a.IATA] = nearby{a.City, a.Cost}
		}
	}
	for _, a := range hacks.DestinationAlternatives(there) {
		if a.IATA != home {
			dests[a.IATA] = nearby{a.City, a.Cost}
		}
	}
	return origins, dests
}

// cityCodes maps every airport of an asked city code (LON) to that code: a fare
// names the airport, and any of them is the asked trip.
func cityCodes(asked ...string) map[string]string {
	codes := map[string]string{}
	for _, code := range asked {
		if city := models.MetroCity(code); city != "" {
			for _, a := range models.AirportsInCity(city) {
				codes[a.Code] = strings.ToUpper(code)
			}
		}
	}
	return codes
}

// addWindowFares gives each fare to the candidate for the same trip, or makes
// one. Fares outside the window or from an airport nobody asked for are left.
func addWindowFares(candidates []*candidate, found []models.FlightResult, input OptimizeInput, origins, dests map[string]nearby) []*candidate {
	byTrip := map[trip]*candidate{}
	for _, c := range candidates {
		if _, dup := byTrip[c.trip()]; !dup && !c.prePriced && c.via == "" {
			byTrip[c.trip()] = c
		}
	}
	asked := cityCodes(input.Origin, input.Destination)
	for _, f := range found {
		t, ok := tripOf(f)
		for _, end := range []*string{&t.from, &t.to, &t.backFrom, &t.backTo} {
			*end = cmp.Or(asked[*end], *end)
		}
		flex := min(input.FlexDays, windowDays)
		if !ok || !inWindow(t.out, input.DepartDate, flex) || (t.back != "") != (input.ReturnDate != "") ||
			(t.back != "" && !inWindow(t.back, input.ReturnDate, flex)) {
			continue
		}
		c := byTrip[t]
		if c == nil {
			if c = windowCandidate(t, input, origins, dests); c == nil {
				continue
			}
			byTrip[t] = c
			candidates = append(candidates, c)
		}
		c.window = append(c.window, f)
	}
	return candidates
}

// tripOf reads a fare's airports and days from its legs.
func tripOf(f models.FlightResult) (trip, bool) {
	var t trip
	for _, l := range f.Legs {
		if len(l.DepartureTime) < len(time.DateOnly) {
			return t, false
		}
		day := l.DepartureTime[:len(time.DateOnly)]
		if l.Direction == "inbound" {
			if t.back == "" {
				t.backFrom, t.back = l.DepartureAirport.Code, day
			}
			t.backTo = l.ArrivalAirport.Code
			continue
		}
		if t.out == "" {
			t.from, t.out = l.DepartureAirport.Code, day
		}
		t.to = l.ArrivalAirport.Code
	}
	return t, t.from != "" && t.to != ""
}

func inWindow(day, asked string, flex int) bool {
	return day >= shiftDate(asked, -flex) && day <= shiftDate(asked, flex)
}

// windowCandidate is the option for a trip only the wide search found, or nil
// when an end is neither the asked airport nor a nearby one.
func windowCandidate(t trip, input OptimizeInput, origins, dests map[string]nearby) *candidate {
	home, there := strings.ToUpper(input.Origin), strings.ToUpper(input.Destination)
	c := &candidate{origin: t.from, dest: t.to, departDate: t.out, returnDate: t.back, backFrom: t.backFrom, backTo: t.backTo, fromWindow: true}
	ends := []struct {
		code, asked string
		near        map[string]nearby
	}{{t.from, home, origins}, {t.to, there, dests}, {t.backFrom, there, dests}, {t.backTo, home, origins}}
	if t.back == "" {
		ends = ends[:2]
	}
	for i, e := range ends {
		n, known := e.near[e.code]
		if e.code != e.asked && !known {
			return nil
		}
		c.ground[i] = n.cost
		c.transferCost += n.cost
	}

	name := func(code string, near map[string]nearby) string {
		if n, ok := near[code]; ok {
			return fmt.Sprintf("%s (%s)", n.city, code)
		}
		return code
	}
	var parts []string
	if t.from != home {
		parts = append(parts, "from "+name(t.from, origins))
	}
	if t.to != there {
		parts = append(parts, "to "+name(t.to, dests))
	}
	if t.back != "" && (t.backFrom != t.to || t.backTo != t.from) {
		parts = append(parts, "back from "+name(t.backFrom, dests)+" to "+name(t.backTo, origins))
	}
	if t.from != home || (t.back != "" && t.backTo != home) {
		c.hackTypes = append(c.hackTypes, "positioning")
	}
	if t.to != there || (t.back != "" && t.backFrom != there) {
		c.hackTypes = append(c.hackTypes, "destination_airport")
	}
	if t.out != input.DepartDate || t.back != input.ReturnDate {
		days := "on " + t.out
		if t.back != "" {
			days = t.out + " to " + t.back
		}
		parts = append(parts, days)
		c.hackTypes = append(c.hackTypes, "date_flex")
	}
	c.strategy = "Fly " + strings.Join(parts, ", ")
	return c
}

// takeWindowFares hands the wide search's fares to the candidates, once their
// own searches are done.
func takeWindowFares(candidates []*candidate, currency string) {
	for _, c := range candidates {
		if len(c.window) == 0 {
			continue
		}
		// Fares are compared by their number, so only in one currency.
		if len(c.flights) > 0 && c.currency != "" && !strings.EqualFold(c.currency, c.window[0].Currency) {
			continue
		}
		c.flights = append(c.flights, c.window...)
		c.searched = true
		if c.currency == "" {
			c.currency = currency
		}
	}
}

// bestPerRoute keeps, of the trips only the wide search found, the cheapest days
// for each set of airports, so near-equal dates do not fill the answer.
func bestPerRoute(candidates []*candidate) []*candidate {
	best := map[trip]*candidate{}
	cost := func(c *candidate) float64 { return c.allInCost + c.unknownBagFee }
	route := func(c *candidate) trip {
		t := c.trip()
		t.out, t.back = "", ""
		return t
	}
	for _, c := range candidates {
		if !c.fromWindow || c.allInCost <= 0 {
			continue
		}
		if b := best[route(c)]; b == nil || cost(c) < cost(b) {
			best[route(c)] = c
		}
	}
	kept := make([]*candidate, 0, len(candidates))
	for _, c := range candidates {
		if !c.fromWindow || best[route(c)] == c {
			kept = append(kept, c)
		}
	}
	return kept
}
