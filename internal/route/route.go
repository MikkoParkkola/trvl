// Package route implements multi-modal routing that combines flights, trains,
// buses, and ferries into optimal itineraries.
//
// The algorithm uses a static hub network of ~25 European cities. For a given
// origin→destination, it identifies geographically reasonable hubs and searches
// for connections through them in parallel. Results are Pareto-filtered on
// price, duration, and number of transfers.
package route

import (
	"context"
	"log/slog"
	"math"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/MikkoParkkola/trvl/internal/destinations"
	"github.com/MikkoParkkola/trvl/internal/flights"
	"github.com/MikkoParkkola/trvl/internal/ground"
	"github.com/MikkoParkkola/trvl/internal/logredact"
	"github.com/MikkoParkkola/trvl/internal/models"
)

var (
	searchFlightsFunc      = flights.SearchFlights
	searchGroundByNameFunc = ground.SearchByName
	convertCurrencyFunc    = destinations.ConvertCurrency
)

// GoogleNote is what a route answer says about Google Flights: its flight
// legs are many searches, and trvl loads one Google page per command
// (MIK-11488 RT.7).
const GoogleNote = "Google Flights was not asked: a route search prices many legs, and trvl loads one Google page per command."

// Options configures a multi-modal route search.
type Options struct {
	DepartAfter           string  // ISO date or datetime
	ArriveBy              string  // ISO date or datetime
	MaxTransfers          int     // max mode changes (default: 3)
	MaxPrice              float64 // max total price (0 = no limit)
	Currency              string  // display currency (default: EUR)
	Prefer                string  // preferred mode: "train", "bus", "ferry", "flight"
	Avoid                 string  // mode to exclude
	MaxHubs               int     // max intermediate cities (default: 1 for MVP)
	SortBy                string  // "price", "duration", "transfers" (default: price)
	AllowBrowserFallbacks bool
}

func (o *Options) defaults() {
	if o.MaxTransfers <= 0 {
		o.MaxTransfers = 3
	}
	if o.Currency == "" {
		o.Currency = "EUR"
	}
	if o.MaxHubs <= 0 {
		o.MaxHubs = 1
	}
	if o.SortBy == "" {
		o.SortBy = "price"
	}
	o.Prefer = strings.ToLower(strings.TrimSpace(o.Prefer))
	o.Avoid = strings.ToLower(strings.TrimSpace(o.Avoid))
	o.SortBy = strings.ToLower(strings.TrimSpace(o.SortBy))
}

// SearchRoute finds multi-modal itineraries from origin to destination.
//
// origin and destination can be IATA codes (HEL, DBV) or city names.
// date is the travel date as "YYYY-MM-DD".
func SearchRoute(ctx context.Context, origin, destination, date string, opts Options) (*models.RouteSearchResult, error) {
	opts.defaults()

	// Resolve origin and destination to hubs.
	originCity := resolveCity(origin)
	destCity := resolveCity(destination)
	originHub, originOK := LookupHub(originCity)
	destHub, destOK := LookupHub(destCity)

	if !originOK {
		// Create a synthetic hub for the origin.
		originHub = Hub{City: originCity, Airports: []string{strings.ToUpper(origin)}}
	}
	if !destOK {
		destHub = Hub{City: destCity, Airports: []string{strings.ToUpper(destination)}}
	}

	// The origin/destination/date triple is the journey itself: logging it puts
	// a user's travel plan in plaintext at Debug. Flow tracing only needs to
	// know the search ran; the counts logged below carry the diagnostic value.
	slog.Debug("route search")

	// Build candidate paths.
	paths := buildPaths(originHub, destHub, opts)

	slog.Debug("candidate paths", "count", len(paths))

	// Fetch legs for all paths in parallel.
	itineraries, statuses := fetchAllPaths(ctx, paths, date, opts)

	slog.Debug("raw itineraries", "count", len(itineraries))

	itineraries = filterItinerariesByConstraints(itineraries, date, opts)

	// Filter: price limit.
	if opts.MaxPrice > 0 {
		filtered := itineraries[:0]
		for _, it := range itineraries {
			if it.PriceProvenance != models.PriceUnavailable && it.TotalPrice <= opts.MaxPrice {
				filtered = append(filtered, it)
			}
		}
		itineraries = filtered
	}

	// Keep best per transport mode to ensure diversity (cheapest flight,
	// cheapest train, cheapest bus, cheapest ferry, cheapest multi-modal),
	// then Pareto-filter the rest.
	itineraries = diverseFilter(itineraries)

	// Sort.
	sortItineraries(itineraries, opts)

	// Cap results.
	if len(itineraries) > 20 {
		itineraries = itineraries[:20]
	}

	result := &models.RouteSearchResult{
		Success:     len(itineraries) > 0,
		Origin:      originHub.City,
		Destination: destHub.City,
		Date:        date,
		Count:       len(itineraries),
		Itineraries: itineraries,
		Notes:       []string{GoogleNote},
	}
	result.ProviderStatuses = mergeRouteStatuses(statuses)
	result.Completeness = models.ComputeCompleteness(result.ProviderStatuses)
	if !result.Success {
		result.Error = "no routes matched the requested providers or filters"
		if len(result.Completeness.Missing) > 0 {
			result.Error = "no routes found; these providers gave no answer: " + strings.Join(result.Completeness.Missing, ", ")
		}
	}
	return result, nil
}

// resolveCity converts an IATA code to a city name, or returns the input as-is.
func resolveCity(input string) string {
	upper := strings.ToUpper(strings.TrimSpace(input))
	// Check if it's an IATA code mapping to a hub.
	city := CityForAirport(upper)
	if city != upper {
		return city
	}
	// Check the models airport names.
	if name, ok := models.AirportNames[upper]; ok {
		// Extract city from "City Airport" format.
		parts := strings.Fields(name)
		if len(parts) > 0 {
			return parts[0]
		}
	}
	if name := models.LookupAirportName(upper); name != upper && models.IsAirportToken(strings.TrimSpace(input)) {
		return name
	}
	// Return with first letter capitalized.
	if len(input) > 0 {
		return strings.ToUpper(input[:1]) + strings.ToLower(input[1:])
	}
	return input
}

// path is a sequence of cities to visit: [origin, hub1, ..., destination].
type path struct {
	cities []Hub
}

// buildPaths generates candidate paths through hub cities.
func buildPaths(origin, dest Hub, opts Options) []path {
	var paths []path

	// Direct path (0 hubs): origin → destination.
	paths = append(paths, path{cities: []Hub{origin, dest}})

	// 1-hub paths: origin → hub → destination.
	// Use 1.5× detour factor and cap at 6 hubs to keep search under 60s.
	if opts.MaxHubs >= 1 && origin.Lat != 0 && dest.Lat != 0 {
		candidates := CandidateHubs(origin, dest, 1.5)
		if len(candidates) > 4 {
			candidates = candidates[:4]
		}
		for _, hub := range candidates {
			paths = append(paths, path{cities: []Hub{origin, hub, dest}})
		}
	}

	return paths
}

// segResult holds flight and ground search results for one segment (city pair).
type segResult struct {
	key      string
	flights  []models.RouteLeg
	ground   []models.RouteLeg
	statuses []models.ProviderStatus
}

// fetchAllPaths searches providers for all path segments in parallel.
func fetchAllPaths(ctx context.Context, paths []path, date string, opts Options) ([]models.RouteItinerary, []models.ProviderStatus) {
	// Collect all unique city pairs to search.
	type segment struct {
		from, to Hub
	}
	segMap := make(map[string]segment)
	for _, p := range paths {
		for i := 0; i < len(p.cities)-1; i++ {
			key := p.cities[i].City + "→" + p.cities[i+1].City
			segMap[key] = segment{from: p.cities[i], to: p.cities[i+1]}
		}
	}

	// Fetch all segments in parallel.
	var wg sync.WaitGroup
	sem := make(chan struct{}, 8)
	results := make(chan segResult, len(segMap)*2)

	for key, seg := range segMap {
		// Flight search.
		if opts.Avoid != "flight" && len(seg.from.Airports) > 0 && len(seg.to.Airports) > 0 {
			wg.Add(1)
			go func(k string, from, to Hub) {
				defer wg.Done()
				if !acquire(ctx, sem) {
					results <- segResult{key: k, statuses: legFailure("flights", ctx.Err())}
					return
				}
				defer func() { <-sem }()
				segCtx, segCancel := context.WithTimeout(ctx, segmentTimeout)
				defer segCancel()
				legs, sts := searchFlightLeg(segCtx, from, to, date, opts)
				if len(legs) > 0 || len(sts) > 0 {
					results <- segResult{key: k, flights: legs, statuses: sts}
				}
			}(key, seg.from, seg.to)
		}

		// Ground search (train/bus/ferry).
		wg.Add(1)
		go func(k string, from, to Hub) {
			defer wg.Done()
			if !acquire(ctx, sem) {
				results <- segResult{key: k, statuses: legFailure("ground", ctx.Err())}
				return
			}
			defer func() { <-sem }()
			segCtx, segCancel := context.WithTimeout(ctx, segmentTimeout)
			defer segCancel()
			legs, sts := searchGroundLeg(segCtx, from, to, date, opts)
			if len(legs) > 0 || len(sts) > 0 {
				results <- segResult{key: k, ground: legs, statuses: sts}
			}
		}(key, seg.from, seg.to)
	}

	go func() {
		wg.Wait()
		close(results)
	}()

	// Collect results by segment key.
	segResults := make(map[string]*segResult)
	var statuses []models.ProviderStatus
	for r := range results {
		statuses = append(statuses, r.statuses...)
		if len(r.flights) == 0 && len(r.ground) == 0 {
			continue
		}
		existing, ok := segResults[r.key]
		if !ok {
			existing = &segResult{key: r.key}
			segResults[r.key] = existing
		}
		existing.flights = append(existing.flights, r.flights...)
		existing.ground = append(existing.ground, r.ground...)
		slog.Debug("segment result", "key", r.key, "flights", len(r.flights), "ground", len(r.ground))
	}

	// Assemble itineraries from paths.
	return assembleItineraries(paths, segResults, opts), statuses
}

// searchFlightLeg searches for flights between two hubs.
func searchFlightLeg(ctx context.Context, from, to Hub, date string, opts Options) ([]models.RouteLeg, []models.ProviderStatus) {
	if len(from.Airports) == 0 || len(to.Airports) == 0 {
		return nil, nil
	}

	// Search the primary airport pair.
	origin := from.Airports[0]
	dest := to.Airports[0]

	result, err := searchFlightsFunc(flights.WithoutGooglePage(ctx), origin, dest, date, flights.SearchOptions{})
	if err != nil {
		slog.Debug("route flight search failed", "err", logredact.Err(err))
		if result != nil {
			return nil, erroredLegStatuses("flights", result.ProviderStatuses, err)
		}
		return nil, legFailure("flights", err)
	}

	if !result.Success || len(result.Flights) == 0 {
		return nil, legStatuses("flights", result.ProviderStatuses, result.Error)
	}

	// Convert the top 5 priced results to RouteLeg. An unpriced flight would
	// add 0 to the itinerary total and make it look cheaper than it is.
	var pricedFlights []models.FlightResult
	for _, f := range result.Flights {
		if f.Price > 0 {
			pricedFlights = append(pricedFlights, f)
		}
	}
	limit := 5
	if len(pricedFlights) < limit {
		limit = len(pricedFlights)
	}
	if limit == 0 {
		// Flights exist but none carries a fare; say so, or the empty route
		// would show only provider hits.
		sts := legStatuses("flights", result.ProviderStatuses, result.Error)
		return nil, append(sts, models.ProviderStatus{ID: "flights", Name: "flights", Status: models.StatusCheckedNoHit, Error: "flights found but none has a fare"})
	}

	var legs []models.RouteLeg
	for _, f := range pricedFlights[:limit] {
		airline := ""
		depTime := ""
		arrTime := ""
		if len(f.Legs) > 0 {
			airline = f.Legs[0].Airline
			depTime = f.Legs[0].DepartureTime
			arrTime = f.Legs[len(f.Legs)-1].ArrivalTime
		}
		provider := airline
		if f.Provider != "" && !strings.EqualFold(f.Provider, "google_flights") {
			provider = f.Provider
		}
		if provider == "" {
			provider = airline
		}
		price := f.Price
		currency := f.Currency
		if opts.Currency != "" && currency != "" && currency != opts.Currency && price > 0 {
			converted, convertedCurrency := convertCurrencyFunc(ctx, price, currency, opts.Currency)
			price = math.Round(converted*100) / 100
			currency = convertedCurrency
		}
		legs = append(legs, models.RouteLeg{
			Mode:      "flight",
			Provider:  provider,
			From:      from.City,
			To:        to.City,
			FromCode:  origin,
			ToCode:    dest,
			Departure: depTime,
			Arrival:   arrTime,
			Duration:  f.Duration,
			Price:     price,
			Currency:  currency,
			Transfers: f.Stops,
		})
	}
	return legs, result.ProviderStatuses
}

// searchGroundLeg searches for ground transport between two hubs.
// It prefers routes with real prices over schedule-only (price=0) results.
func searchGroundLeg(ctx context.Context, from, to Hub, date string, opts Options) ([]models.RouteLeg, []models.ProviderStatus) {
	result, err := searchGroundByNameFunc(ctx, from.City, to.City, date, ground.SearchOptions{
		Currency:              opts.Currency,
		AllowBrowserFallbacks: opts.AllowBrowserFallbacks,
	})
	if err != nil {
		slog.Debug("route ground search failed", "err", logredact.Err(err))
		if result != nil {
			return nil, erroredLegStatuses("ground", result.ProviderStatuses, err)
		}
		return nil, legFailure("ground", err)
	}

	if !result.Success || len(result.Routes) == 0 {
		return nil, legStatuses("ground", result.ProviderStatuses, result.Error)
	}

	var allowed []models.GroundRoute
	for _, r := range result.Routes {
		if opts.Avoid != "" && strings.EqualFold(r.Type, opts.Avoid) {
			continue
		}
		allowed = append(allowed, r)
	}
	if len(allowed) == 0 {
		sts := legStatuses("ground", result.ProviderStatuses, "")
		return nil, append(sts, models.ProviderStatus{ID: "ground", Name: "ground", Status: models.StatusCheckedNoHit, Error: "every ground option excluded by --avoid " + opts.Avoid})
	}

	// Separate priced routes from schedule-only (price=0) routes.
	// For multi-modal routing, priced routes are far more useful.
	var priced, scheduleOnly []models.GroundRoute
	for _, r := range allowed {
		if r.Price > 0 {
			priced = append(priced, r)
		} else {
			scheduleOnly = append(scheduleOnly, r)
		}
	}

	// Take top 5 priced routes + 1 schedule-only for timetable reference.
	var selected []models.GroundRoute
	limit := 5
	if len(priced) < limit {
		limit = len(priced)
	}
	selected = append(selected, priced[:limit]...)
	if len(scheduleOnly) > 0 && len(selected) == 0 {
		selected = append(selected, scheduleOnly[0])
	}

	var legs []models.RouteLeg
	for _, r := range selected {
		price := r.Price
		currency := r.Currency
		if opts.Currency != "" && currency != "" && currency != opts.Currency && price > 0 {
			converted, convertedCurrency := convertCurrencyFunc(ctx, price, currency, opts.Currency)
			price = math.Round(converted*100) / 100
			currency = convertedCurrency
		}
		legs = append(legs, models.RouteLeg{
			Mode:      r.Type,
			Provider:  r.Provider,
			From:      from.City,
			To:        to.City,
			Departure: r.Departure.Time,
			Arrival:   r.Arrival.Time,
			Duration:  r.Duration,
			Price:     price,
			Currency:  currency,
			Transfers: r.Transfers,
			// The provider may not know the count; the leg must not pass for direct.
			TransfersUnknown: r.TransfersUnknown,
			BookingURL:       r.BookingURL,
			BookingURLKind:   models.ClassifyBookingURL(r.Provider, r.BookingURL),
		})
	}
	return legs, result.ProviderStatuses
}

// assembleItineraries combines segment results into complete itineraries.
func assembleItineraries(paths []path, segResults map[string]*segResult, opts Options) []models.RouteItinerary {
	var itineraries []models.RouteItinerary

	for _, p := range paths {
		if len(p.cities) < 2 {
			continue
		}

		// For direct (2-city) paths, each leg option is an itinerary.
		if len(p.cities) == 2 {
			key := p.cities[0].City + "→" + p.cities[1].City
			sr, ok := segResults[key]
			if !ok {
				continue
			}
			allLegs := append(sr.flights, sr.ground...)
			for _, leg := range allLegs {
				if opts.Avoid != "" && strings.EqualFold(leg.Mode, opts.Avoid) {
					continue
				}
				it := singleLegItinerary(leg)
				// Same cap as combineSegments. A count that is not known is
				// a lower bound: kept (and flagged) unless that bound exceeds it.
				if opts.MaxTransfers > 0 && it.Transfers > opts.MaxTransfers {
					continue
				}
				itineraries = append(itineraries, it)
			}
			continue
		}

		// For hub paths (3+ cities), combine segments.
		itineraries = append(itineraries, combineSegments(p, segResults, opts)...)
	}

	return itineraries
}

// singleLegItinerary wraps a single leg into an itinerary. Its changes are the
// leg's own, as combineSegments counts them for hub routes.
func singleLegItinerary(leg models.RouteLeg) models.RouteItinerary {
	return withTotals(models.RouteItinerary{
		Legs:             []models.RouteLeg{leg},
		TotalDuration:    leg.Duration,
		Transfers:        leg.Transfers,
		TransfersUnknown: leg.TransfersUnknown,
		DepartTime:       leg.Departure,
		ArriveTime:       leg.Arrival,
	})
}

// combineSegments builds multi-leg itineraries for a hub path.
// For a 3-city path [A, H, B], it combines leg1 (A→H) with leg2 (H→B).
func combineSegments(p path, segResults map[string]*segResult, opts Options) []models.RouteItinerary {
	if len(p.cities) != 3 {
		return nil // MVP: only 1-hub paths
	}

	key1 := p.cities[0].City + "→" + p.cities[1].City
	key2 := p.cities[1].City + "→" + p.cities[2].City

	sr1, ok1 := segResults[key1]
	sr2, ok2 := segResults[key2]
	if !ok1 || !ok2 {
		slog.Debug("combine missing segment", "key1", key1, "ok1", ok1, "key2", key2, "ok2", ok2)
		return nil
	}
	slog.Debug("combine segments", "key1", key1, "flights1", len(sr1.flights), "ground1", len(sr1.ground),
		"key2", key2, "flights2", len(sr2.flights), "ground2", len(sr2.ground))

	// Take top 2 flights + top 2 ground per segment to ensure mode diversity.
	legs1 := selectDiverseLegs(sr1.flights, sr1.ground, 2)
	legs2 := selectDiverseLegs(sr2.flights, sr2.ground, 2)

	var itineraries []models.RouteItinerary
	for _, l1 := range legs1 {
		if opts.Avoid != "" && strings.EqualFold(l1.Mode, opts.Avoid) {
			continue
		}
		for _, l2 := range legs2 {
			if opts.Avoid != "" && strings.EqualFold(l2.Mode, opts.Avoid) {
				continue
			}

			// Check temporal feasibility.
			if l1.Arrival != "" && l2.Departure != "" {
				if !IsConnectionFeasible(l1.Arrival, l2.Departure, l1.Mode, l2.Mode) {
					slog.Debug("skip infeasible", "l1", l1.Mode, "l2", l2.Mode, "arr", l1.Arrival, "dep", l2.Departure)
					continue
				}
				slog.Debug("feasible connection", "l1", l1.Mode, "l2", l2.Mode, "arr", l1.Arrival, "dep", l2.Departure)
			}

			totalDuration := computeTotalDuration(l1, l2)
			transfers := 1 // one mode change at the hub
			if l1.Mode == l2.Mode {
				transfers = 0
			}
			transfers += l1.Transfers + l2.Transfers

			if opts.MaxTransfers > 0 && transfers > opts.MaxTransfers {
				continue
			}

			itineraries = append(itineraries, withTotals(models.RouteItinerary{
				Legs:          []models.RouteLeg{l1, l2},
				TotalDuration: totalDuration,
				Transfers:     transfers,
				// A leg's count that is not known makes the total a lower
				// bound; the MaxTransfers check above cannot prove it exceeded.
				TransfersUnknown: l1.TransfersUnknown || l2.TransfersUnknown,
				DepartTime:       l1.Departure,
				ArriveTime:       l2.Arrival,
			}))
		}
	}

	return itineraries
}

// computeTotalDuration computes the total duration including connection time.
func computeTotalDuration(l1, l2 models.RouteLeg) int {
	// Two instants with offsets subtract exactly.
	if d1, z1, ok1 := parseClock(l1.Departure); ok1 && z1 {
		if a2, z2, ok2 := parseClock(l2.Arrival); ok2 && z2 && a2.After(d1) {
			return int(a2.Sub(d1).Minutes())
		}
	}
	// Otherwise the endpoints may sit in different zones: add the two ride
	// times and the change, which happens at one place (#816).
	if l1.Duration > 0 && l2.Duration > 0 {
		if gap, ok := clockGap(l1.Arrival, l2.Departure); ok && gap >= 0 {
			return l1.Duration + int(gap.Minutes()) + l2.Duration
		}
	}
	// Both endpoints as clock readings: right when the trip stays in one zone.
	if l1.Departure != "" && l2.Arrival != "" {
		depart := parseTime(l1.Departure)
		arrive := parseTime(l2.Arrival)
		if !depart.IsZero() && !arrive.IsZero() {
			if d := wallClock(arrive).Sub(wallClock(depart)); d > 0 {
				return int(d.Minutes())
			}
		}
	}
	// Fallback: sum durations + minimum connection time.
	conn := MinConnectionTime(l1.Mode, l2.Mode)
	return l1.Duration + l2.Duration + int(conn.Minutes())
}

// parseTime attempts to parse an ISO 8601 datetime string.
// It delegates to parseFlexTime (defined in timing.go) which shares the same layouts.
func parseTime(s string) time.Time {
	t, _ := parseFlexTime(s)
	return t
}

// paretoFilter removes itineraries that are dominated on all three criteria.
func paretoFilter(its []models.RouteItinerary) []models.RouteItinerary {
	if len(its) <= 1 {
		return its
	}
	var result []models.RouteItinerary
	for i, a := range its {
		dominated := false
		for j, b := range its {
			if i == j {
				continue
			}
			// A count that is not known cannot be shown no worse, so with one on
			// either side nothing dominates on transfers and both stay.
			known := !a.TransfersUnknown && !b.TransfersUnknown
			if a.PriceProvenance == models.PriceUnavailable || b.PriceProvenance == models.PriceUnavailable {
				known = false // an unknown total is no better and no worse (MIK-11055)
			}
			if known && b.TotalPrice <= a.TotalPrice &&
				b.TotalDuration <= a.TotalDuration &&
				b.Transfers <= a.Transfers &&
				(b.TotalPrice < a.TotalPrice || b.TotalDuration < a.TotalDuration || b.Transfers < a.Transfers) {
				dominated = true
				break
			}
		}
		if !dominated {
			result = append(result, a)
		}
	}
	return result
}

func filterItinerariesByConstraints(its []models.RouteItinerary, date string, opts Options) []models.RouteItinerary {
	departAfter, hasDepartAfter := parseConstraintTime(date, opts.DepartAfter)
	arriveBy, hasArriveBy := parseConstraintTime(date, opts.ArriveBy)
	if !hasDepartAfter && !hasArriveBy {
		return its
	}

	filtered := its[:0]
	for _, it := range its {
		if hasDepartAfter {
			early, ok := departAfter.before(it.DepartTime)
			if !ok || early {
				continue
			}
		}
		if hasArriveBy {
			late, ok := arriveBy.after(it.ArriveTime)
			if !ok || late {
				continue
			}
		}
		filtered = append(filtered, it)
	}
	return filtered
}

func itineraryPreferenceRank(it models.RouteItinerary, prefer string) int {
	if prefer == "" {
		return 0
	}
	for _, leg := range it.Legs {
		if strings.EqualFold(leg.Mode, prefer) {
			return 0
		}
	}
	return 1
}

// sortItineraries sorts by the requested criterion.
func sortItineraries(its []models.RouteItinerary, opts Options) {
	sort.Slice(its, func(i, j int) bool {
		iPref := itineraryPreferenceRank(its[i], opts.Prefer)
		jPref := itineraryPreferenceRank(its[j], opts.Prefer)
		if iPref != jPref {
			return iPref < jPref
		}

		switch opts.SortBy {
		case "duration":
			if its[i].TotalDuration == its[j].TotalDuration {
				return rankPrice(its[i]) < rankPrice(its[j])
			}
			return its[i].TotalDuration < its[j].TotalDuration
		case "transfers":
			if its[i].TransfersUnknown != its[j].TransfersUnknown {
				return !its[i].TransfersUnknown
			}
			if its[i].Transfers == its[j].Transfers {
				return rankPrice(its[i]) < rankPrice(its[j])
			}
			return its[i].Transfers < its[j].Transfers
		default: // "price"
			if rankPrice(its[i]) == rankPrice(its[j]) {
				return its[i].TotalDuration < its[j].TotalDuration
			}
			return rankPrice(its[i]) < rankPrice(its[j])
		}
	})
}

// selectDiverseLegs picks the top N flights and top N ground legs to ensure
// both air and ground options are represented in hub combinations.
func selectDiverseLegs(flightLegs, groundLegs []models.RouteLeg, n int) []models.RouteLeg {
	var result []models.RouteLeg
	limit := n
	if len(flightLegs) < limit {
		limit = len(flightLegs)
	}
	result = append(result, flightLegs[:limit]...)

	limit = n
	if len(groundLegs) < limit {
		limit = len(groundLegs)
	}
	result = append(result, groundLegs[:limit]...)
	return result
}

// itineraryModeKey returns a string representing the transport mode(s) of an itinerary.
func itineraryModeKey(it models.RouteItinerary) string {
	if len(it.Legs) == 1 {
		return it.Legs[0].Mode
	}
	var modes []string
	for _, l := range it.Legs {
		modes = append(modes, l.Mode)
	}
	return strings.Join(modes, "+")
}

// diverseFilter keeps the cheapest itinerary per transport mode, then
// Pareto-filters the remainder. This ensures the user sees the best flight,
// best train, best bus, best ferry, and best multi-modal option even when
// one mode dominates on price.
func diverseFilter(its []models.RouteItinerary) []models.RouteItinerary {
	if len(its) <= 1 {
		return its
	}

	// Sort by price so the first per mode is the cheapest.
	sortItineraries(its, Options{SortBy: "price"})
	kept := make(map[string]bool)
	var result []models.RouteItinerary
	var rest []models.RouteItinerary

	for _, it := range its {
		key := itineraryModeKey(it)
		if !kept[key] {
			kept[key] = true
			result = append(result, it)
		} else {
			rest = append(rest, it)
		}
	}

	// Pareto-filter the remainder and add non-dominated ones.
	filtered := paretoFilter(rest)
	result = append(result, filtered...)

	return result
}
