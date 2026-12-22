package flights

import (
	"context"
	"sort"
	"strings"
	"time"

	"github.com/MikkoParkkola/trvl/internal/batchexec"
	"github.com/MikkoParkkola/trvl/internal/models"
)

// currencyConverter converts amount from one currency to another, returning the
// converted amount and the resulting currency code. Injected for testability so
// the default offline test suite never hits the network.
type currencyConverter func(ctx context.Context, amount float64, from, to string) (float64, string)

const flightTimeLayout = "2006-01-02T15:04"

// mergeFlightResults is mergeRankedFlights for a caller that has no use for the
// fares shown apart.
func mergeFlightResults(googleFlights, kiwiFlights, skiplaggedFlights []models.FlightResult, opts SearchOptions, extra ...[]models.FlightResult) []models.FlightResult {
	merged, _ := mergeRankedFlights(context.Background(), googleFlights, kiwiFlights, skiplaggedFlights, opts, extra...)
	return merged
}

// mergeRankedFlights merges fares already in the ranking currency. It returns
// the merged, filtered, sorted rows and the fares it could not rank: those
// whose carry-on fee has no rate into the fare's currency.
func mergeRankedFlights(ctx context.Context, googleFlights, kiwiFlights, skiplaggedFlights []models.FlightResult, opts SearchOptions, extra ...[]models.FlightResult) (merged, unranked []models.FlightResult) {
	merged = make([]models.FlightResult, 0, len(googleFlights)+len(kiwiFlights)+len(skiplaggedFlights))
	merged = append(merged, googleFlights...)
	merged = append(merged, kiwiFlights...)
	merged = append(merged, skiplaggedFlights...)
	for _, ex := range extra {
		merged = append(merged, ex...)
	}
	merged = filterFlightResults(merged, opts)
	// Collapse the same physical itinerary returned by multiple providers into
	// one result carrying every provider as a PriceSource (cheapest headline).
	merged = models.ResolveFlightSources(merged)
	// Carry-on-baseline comparable price (base fare + unavoidable carry-on fee on
	// overhead-only LCCs) so ranking is not fooled by bare LCC fares. FF benefits
	// + checked-bag preference refine this at the MCP layer (user profile).
	merged, unranked = baselineFees(ctx, merged)
	sortFlightResults(merged, opts.SortBy)
	return merged, unranked
}

// applyComparableBaseline is baselineFees for a caller with no use for the
// fares it could not price.
func applyComparableBaseline(flights []models.FlightResult) {
	baselineFees(context.Background(), flights)
}

// carryOnFeeCurrency is the currency the baggage package states its fees in.
const carryOnFeeCurrency = "EUR"

// baselineFees sets ComparablePrice for each flight using the no-status,
// carry-on-only all-in cost, in the fare's own currency: the fee is stated in
// EUR, so it is converted at the search's rate before it is added. Rows are
// changed in place. A fare whose fee has no rate into its currency is not
// priced: it is returned in unranked and left out of the first slice. Nothing
// reads preferences or the network but the converter.
func baselineFees(ctx context.Context, flights []models.FlightResult) (priced, unranked []models.FlightResult) {
	priced = flights[:0:0]
	for i := range flights {
		f := &flights[i]
		if len(f.Legs) == 0 || f.Price <= 0 || f.Legs[0].AirlineCode == "" {
			priced = append(priced, *f)
			continue
		}
		allIn, breakdown, ok := AllInCostIn(ctx, f.Price, f.Currency, f.Legs[0].AirlineCode, false, true, nil)
		if !ok {
			unranked = append(unranked, *f)
			continue
		}
		if allIn > f.Price {
			f.ComparablePrice = allIn
			f.ComparableBreakdown = breakdown
		}
		priced = append(priced, *f)
	}
	return priced, unranked
}

func filterFlightResults(flights []models.FlightResult, opts SearchOptions) []models.FlightResult {
	if len(flights) == 0 {
		return nil
	}

	filtered := make([]models.FlightResult, 0, len(flights))
	for _, f := range flights {
		if opts.MaxPrice > 0 && f.Price > float64(opts.MaxPrice) {
			continue
		}
		if opts.MaxDuration > 0 && f.Duration > opts.MaxDuration {
			continue
		}
		if opts.MaxStops == models.NonStop && f.Stops > 0 {
			continue
		}
		if opts.MaxStops == models.OneStop && f.Stops > 1 {
			continue
		}
		if !flightDepartsWithinWindow(f, opts.DepartAfter, opts.DepartBefore) {
			continue
		}
		filtered = append(filtered, f)
	}

	if len(opts.Airlines) > 0 {
		filtered = filterFlightsByAirline(filtered, opts.Airlines)
	}
	if opts.RequireCheckedBag {
		filtered = filterFlightsWithCheckedBag(filtered)
	}
	if len(opts.Alliances) > 0 {
		filtered = filterFlightsByAlliance(filtered, opts.Alliances)
	}

	return filtered
}

func filterFlightsByAirline(flights []models.FlightResult, airlines []string) []models.FlightResult {
	if len(flights) == 0 {
		return nil
	}

	want := make(map[string]bool, len(airlines))
	for _, airline := range airlines {
		code := strings.TrimSpace(strings.ToUpper(airline))
		if code != "" {
			want[code] = true
		}
	}
	if len(want) == 0 {
		return flights
	}

	filtered := flights[:0]
	for _, f := range flights {
		matched := false
		for _, leg := range f.Legs {
			if want[strings.ToUpper(leg.AirlineCode)] {
				matched = true
				break
			}
		}
		if matched {
			filtered = append(filtered, f)
		}
	}
	return filtered
}

func flightDepartsWithinWindow(f models.FlightResult, after, before string) bool {
	if after == "" && before == "" {
		return true
	}
	if len(f.Legs) == 0 || len(f.Legs[0].DepartureTime) < len("2006-01-02T15:04") {
		return false
	}

	clock := f.Legs[0].DepartureTime[len("2006-01-02T"):]
	if after != "" && clock < after {
		return false
	}
	if before != "" && clock > before {
		return false
	}
	return true
}

func sortFlightResults(flights []models.FlightResult, sortBy models.SortBy) {
	sort.SliceStable(flights, func(i, j int) bool {
		left := flights[i]
		right := flights[j]

		switch sortBy {
		case models.SortDuration:
			if left.Duration != right.Duration {
				return left.Duration < right.Duration
			}
		case models.SortDepartureTime:
			if cmp := compareFlightTimes(flightDeparture(left), flightDeparture(right)); cmp != 0 {
				return cmp < 0
			}
		case models.SortArrivalTime:
			if cmp := compareFlightTimes(flightArrival(left), flightArrival(right)); cmp != 0 {
				return cmp < 0
			}
		default:
			if cmp := compareFlightPrices(left.PriceForRanking(), right.PriceForRanking()); cmp != 0 {
				return cmp < 0
			}
		}

		if cmp := compareFlightPrices(left.PriceForRanking(), right.PriceForRanking()); cmp != 0 {
			return cmp < 0
		}
		if left.Duration != right.Duration {
			return left.Duration < right.Duration
		}
		if cmp := compareFlightTimes(flightDeparture(left), flightDeparture(right)); cmp != 0 {
			return cmp < 0
		}
		if routeCmp := strings.Compare(flightSortKey(left), flightSortKey(right)); routeCmp != 0 {
			return routeCmp < 0
		}
		return strings.Compare(left.Provider, right.Provider) < 0
	})
}

// compareFlightPrices orders two ranking prices ascending (cheapest first),
// EXCEPT that a non-positive price (<= 0) always sorts AFTER any real positive
// price. A price-less fare — e.g. a native Google round-trip whose total is only
// revealed at booking, which arrives with Price 0 — must never be treated as the
// cheapest (EUR 0) and outrank genuinely-priced results. Such fares are still
// retained (they carry a "price selected at booking" note); they just rank last
// among themselves rather than first overall. Two non-positive prices compare
// equal so the remaining tiebreakers (duration, departure, route) still apply.
func compareFlightPrices(left, right float64) int {
	leftReal := left > 0
	rightReal := right > 0
	switch {
	case leftReal && !rightReal:
		return -1
	case !leftReal && rightReal:
		return 1
	case !leftReal && !rightReal:
		return 0
	case left < right:
		return -1
	case left > right:
		return 1
	default:
		return 0
	}
}

func compareFlightTimes(left, right time.Time) int {
	switch {
	case left.IsZero() && right.IsZero():
		return 0
	case left.IsZero():
		return 1
	case right.IsZero():
		return -1
	case left.Before(right):
		return -1
	case left.After(right):
		return 1
	default:
		return 0
	}
}

func flightDeparture(f models.FlightResult) time.Time {
	if len(f.Legs) == 0 {
		return time.Time{}
	}
	t, _ := time.Parse(flightTimeLayout, f.Legs[0].DepartureTime)
	return t
}

func flightArrival(f models.FlightResult) time.Time {
	if len(f.Legs) == 0 {
		return time.Time{}
	}
	t, _ := time.Parse(flightTimeLayout, f.Legs[len(f.Legs)-1].ArrivalTime)
	return t
}

func flightSortKey(f models.FlightResult) string {
	if len(f.Legs) == 0 {
		return ""
	}

	parts := []string{f.Legs[0].DepartureAirport.Code}
	for _, leg := range f.Legs {
		parts = append(parts, leg.ArrivalAirport.Code)
	}
	return strings.Join(parts, "->")
}

func flightSearchCurrency(result *models.FlightSearchResult) string {
	if result != nil {
		for _, f := range result.Flights {
			if f.Currency != "" {
				return f.Currency
			}
		}
	}
	return "EUR"
}

func tripTypeForSearch(opts SearchOptions) string {
	if opts.ReturnDate != "" {
		return "round_trip"
	}
	return "one_way"
}

func kiwiSearchEligible(client *batchexec.Client, opts SearchOptions) bool {
	if client == nil || client != batchexec.SharedClient() {
		return false
	}
	return kiwiEligibleOptions(opts)
}

// skiplaggedSearchEligible mirrors kiwiSearchEligible's client guard so the
// Skiplagged provider only fires under the production shared client.
// Tests that inject a custom batchexec client via SearchFlightsWithClient
// auto-skip Skiplagged, preserving deterministic offline test behaviour
// (matches Kiwi's existing pattern; see PR #N for context).
func skiplaggedSearchEligible(client *batchexec.Client, opts SearchOptions) bool {
	if client == nil || client != batchexec.SharedClient() {
		return false
	}
	return skiplaggedEligibleOptions(opts)
}

func skiplaggedEligibleOptions(opts SearchOptions) bool {
	// Skiplagged supports return dates, cabin class, max stops, sort, and
	// adults — but not airline/alliance filters or baggage requirements.
	if len(opts.Airlines) > 0 || len(opts.Alliances) > 0 {
		return false
	}
	if opts.CarryOnBags > 0 || opts.CheckedBags > 0 || opts.RequireCheckedBag {
		return false
	}
	if opts.ExcludeBasic || opts.LessEmissions {
		return false
	}
	return true
}

func kiwiEligibleOptions(opts SearchOptions) bool {
	if opts.ReturnDate != "" {
		return false
	}
	if len(opts.Airlines) > 0 || len(opts.Alliances) > 0 {
		return false
	}
	if opts.CarryOnBags > 0 || opts.CheckedBags > 0 {
		return false
	}
	if opts.RequireCheckedBag || opts.ExcludeBasic || opts.LessEmissions {
		return false
	}
	return true
}

// ryanairSearchEligible mirrors the shared-client guard used by Kiwi/Skiplagged
// so the Ryanair provider only fires under the production shared client (tests
// that inject a custom client auto-skip it).
func ryanairSearchEligible(client *batchexec.Client, opts SearchOptions) bool {
	if client == nil || client != batchexec.SharedClient() {
		return false
	}
	return ryanairEligibleOptions(opts)
}

// ryanairEligibleOptions reports whether a search can be served by Ryanair's
// one-way Fare Finder. Ryanair is non-aligned, economy-only here, and the Fare
// Finder is one-way nonstop; round-trip / non-economy / alliance filters skip it.
func ryanairEligibleOptions(opts SearchOptions) bool {
	if opts.ReturnDate != "" {
		return false
	}
	if len(opts.Alliances) > 0 {
		return false
	}
	if opts.CabinClass != 0 && opts.CabinClass != models.Economy {
		return false
	}
	// If an airline filter is set, it must include Ryanair (FR).
	if len(opts.Airlines) > 0 {
		ok := false
		for _, a := range opts.Airlines {
			if strings.EqualFold(strings.TrimSpace(a), "FR") {
				ok = true
				break
			}
		}
		if !ok {
			return false
		}
	}
	return true
}

// wizzairSearchEligible mirrors the shared-client guard used by Kiwi/Skiplagged/
// Ryanair so the Wizz Air provider only fires under the production shared client
// (tests that inject a custom client auto-skip it).
func wizzairSearchEligible(client *batchexec.Client, opts SearchOptions) bool {
	if client == nil || client != batchexec.SharedClient() {
		return false
	}
	return wizzairEligibleOptions(opts)
}

// wizzairEligibleOptions reports whether a search can be served by Wizz Air's
// timetable endpoint. Wizz is non-aligned and the timetable is one-way nonstop
// economy; round-trip / non-economy / alliance filters skip it. An airline
// filter, if present, must include Wizz Air (W6).
func wizzairEligibleOptions(opts SearchOptions) bool {
	if opts.ReturnDate != "" {
		return false
	}
	if len(opts.Alliances) > 0 {
		return false
	}
	if opts.CabinClass != 0 && opts.CabinClass != models.Economy {
		return false
	}
	if len(opts.Airlines) > 0 {
		ok := false
		for _, a := range opts.Airlines {
			if strings.EqualFold(strings.TrimSpace(a), "W6") {
				ok = true
				break
			}
		}
		if !ok {
			return false
		}
	}
	return true
}

// transaviaSearchEligible gates the Transavia provider. Unlike the other LCC
// providers, Transavia requires a free developer API key (TRANSAVIA_API_KEY) —
// it mirrors the AFKLM opt-in semantics: a no-op skip when the key is absent.
// The shared-client guard keeps it out of injected-client unit tests.
func transaviaSearchEligible(client *batchexec.Client, opts SearchOptions) bool {
	if client == nil || client != batchexec.SharedClient() {
		return false
	}
	if !transaviaConfigured() {
		return false
	}
	return transaviaEligibleOptions(opts)
}

// transaviaEligibleOptions reports whether a search can be served by Transavia's
// Flight Offers API. Transavia is non-aligned and the offers search here is
// one-way; round-trip / alliance filters skip it. An airline filter, if present,
// must include Transavia (HV) or Transavia France (TO).
func transaviaEligibleOptions(opts SearchOptions) bool {
	if opts.ReturnDate != "" {
		return false
	}
	if len(opts.Alliances) > 0 {
		return false
	}
	if len(opts.Airlines) > 0 {
		ok := false
		for _, a := range opts.Airlines {
			code := strings.ToUpper(strings.TrimSpace(a))
			if code == "HV" || code == "TO" {
				ok = true
				break
			}
		}
		if !ok {
			return false
		}
	}
	return true
}

// easyjetSearchEligible gates the easyJet provider. Like Transavia it is opt-in:
// the public availability API is Akamai bot-defended (HTTP 403), so it only
// fires when the operator supplies a reachable endpoint via EASYJET_API_BASE.
// The shared-client guard keeps it out of injected-client unit tests.
func easyjetSearchEligible(client *batchexec.Client, opts SearchOptions) bool {
	if client == nil || client != batchexec.SharedClient() {
		return false
	}
	if !easyjetConfigured() {
		return false
	}
	return easyjetEligibleOptions(opts)
}

// easyjetEligibleOptions reports whether a search can be served by easyJet's
// availability endpoint. easyJet is non-aligned and the availability search here
// is one-way nonstop economy; round-trip / non-economy / alliance filters skip
// it. An airline filter, if present, must include easyJet (U2).
func easyjetEligibleOptions(opts SearchOptions) bool {
	if opts.ReturnDate != "" {
		return false
	}
	if len(opts.Alliances) > 0 {
		return false
	}
	if opts.CabinClass != 0 && opts.CabinClass != models.Economy {
		return false
	}
	if len(opts.Airlines) > 0 {
		ok := false
		for _, a := range opts.Airlines {
			if strings.EqualFold(strings.TrimSpace(a), "U2") {
				ok = true
				break
			}
		}
		if !ok {
			return false
		}
	}
	return true
}

// vuelingSearchEligible gates the Vueling provider. Like easyJet it is opt-in:
// the public booking/availability engine is Akamai Bot Manager-defended, so it
// only fires when the operator supplies a reachable endpoint via
// VUELING_API_BASE. The shared-client guard keeps it out of injected-client unit
// tests.
func vuelingSearchEligible(client *batchexec.Client, opts SearchOptions) bool {
	if client == nil || client != batchexec.SharedClient() {
		return false
	}
	if !vuelingConfigured() {
		return false
	}
	return vuelingEligibleOptions(opts)
}

// vuelingEligibleOptions reports whether a search can be served by Vueling's
// availability endpoint. Vueling is non-aligned and the availability search here
// is one-way nonstop economy; round-trip / non-economy / alliance filters skip
// it. An airline filter, if present, must include Vueling (VY).
func vuelingEligibleOptions(opts SearchOptions) bool {
	if opts.ReturnDate != "" {
		return false
	}
	if len(opts.Alliances) > 0 {
		return false
	}
	if opts.CabinClass != 0 && opts.CabinClass != models.Economy {
		return false
	}
	if len(opts.Airlines) > 0 {
		ok := false
		for _, a := range opts.Airlines {
			if strings.EqualFold(strings.TrimSpace(a), "VY") {
				ok = true
				break
			}
		}
		if !ok {
			return false
		}
	}
	return true
}

// norwegianSearchEligible gates the Norwegian provider. Like easyJet and Vueling
// it is opt-in: the public site/booking funnel is Cloudflare Bot
// Management-defended (HTTP 403 `cf-mitigated: challenge`), so it only fires when
// the operator supplies a reachable endpoint via NORWEGIAN_API_BASE. The
// shared-client guard keeps it out of injected-client unit tests.
func norwegianSearchEligible(client *batchexec.Client, opts SearchOptions) bool {
	if client == nil || client != batchexec.SharedClient() {
		return false
	}
	if !norwegianConfigured() {
		return false
	}
	return norwegianEligibleOptions(opts)
}

// norwegianEligibleOptions reports whether a search can be served by Norwegian's
// availability endpoint. Norwegian is non-aligned and the availability search
// here is one-way nonstop economy; round-trip / non-economy / alliance filters
// skip it. An airline filter, if present, must include Norwegian (DY).
func norwegianEligibleOptions(opts SearchOptions) bool {
	if opts.ReturnDate != "" {
		return false
	}
	if len(opts.Alliances) > 0 {
		return false
	}
	if opts.CabinClass != 0 && opts.CabinClass != models.Economy {
		return false
	}
	if len(opts.Airlines) > 0 {
		ok := false
		for _, a := range opts.Airlines {
			if strings.EqualFold(strings.TrimSpace(a), "DY") {
				ok = true
				break
			}
		}
		if !ok {
			return false
		}
	}
	return true
}

// okOrNoHit returns StatusCheckedNoHit when a provider succeeded but returned
// zero results (a definitive "checked, found nothing"), else StatusOK.
// Distinguishing this from a failure/timeout is the evidence-envelope contract.
func okOrNoHit(n int) string {
	if n == 0 {
		return models.StatusCheckedNoHit
	}
	return models.StatusOK
}
