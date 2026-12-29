package flights

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"

	"github.com/MikkoParkkola/trvl/internal/batchexec"
	"github.com/MikkoParkkola/trvl/internal/models"
	"github.com/MikkoParkkola/trvl/internal/searchctx"
)

// Round-trip support combines two complementary sources:
//
//  1. NATIVE round-trip fares — Google Flights (tripType=1 with both segments in
//     one request) and Skiplagged both price a return trip as a single, often
//     discounted fare. These are true round-trip tickets and are preferred when
//     cheaper. (Google's native path was wrongly disabled after #198, which was a
//     transient rate-limit, not a structural rejection — verified live, the
//     native request returns a parseable flight array. See
//     searchGoogleNativeRoundTrip / searchNativeRoundTrip.)
//  2. COMPOSITION — two independent one-way searches (outbound origin->destination,
//     inbound destination->origin) paired into combined itineraries. This reuses
//     the full one-way provider fan-out (Google, Kiwi, Ryanair, Wizz, …) and
//     uniquely covers cross-carrier combinations (e.g. Google out + Ryanair back)
//     that no single native fare offers.
//
// All candidates are merged and sorted cheapest-first, so a discounted native
// round-trip naturally outranks a pricier composed pair. FareType keeps the two
// honestly distinguishable: composed itineraries are explicitly two separate
// one-way tickets (FareSplitTickets) and carry a warning so callers never mistake
// the summed price for a single bookable fare. A native fare is FareRoundTrip
// only when it carries both directions with their price; a native quote for an
// outbound alone keeps an empty FareType and says the return is chosen at booking.

const (
	// roundTripLegCandidates bounds how many of the cheapest priced one-way
	// options from each direction are considered when pairing, capping the
	// N(outbound) x N(inbound) combinatorial blow-up. The cheapest nonstop joins
	// them when it is dearer (topPricedFlights).
	roundTripLegCandidates = 8
	// roundTripMaxResults bounds the number of composed itineraries returned,
	// sorted cheapest-total first. When more pairings exist than this, the
	// composer reports the truncation in its provider status (never silently).
	roundTripMaxResults = 12
)

// searchSkiplaggedNativeRT is Skiplagged's native round-trip search. Tests
// replace it: Skiplagged answers only through the shared client.
var searchSkiplaggedNativeRT = searchNativeRoundTrip

// searchLeg is one one-way leg of a composed round trip. Tests replace it:
// the legs otherwise need a live provider. It is set in init because
// SearchFlightsWithClient reaches the round-trip composer, which reads it.
var searchLeg func(context.Context, *batchexec.Client, string, string, string, SearchOptions) (*models.FlightSearchResult, error)

func init() { searchLeg = SearchFlightsWithClient }

// together runs every fn at the same time and returns when all have ended. A
// crash in one is raised in the caller, where it would be without together.
func together(fns ...func()) {
	crashes := make(chan any, len(fns))
	for _, fn := range fns {
		go func() {
			defer func() { crashes <- recover() }()
			fn()
		}()
	}
	var crash any
	for range fns {
		if r := <-crashes; r != nil {
			crash = r
		}
	}
	if crash != nil {
		panic(crash)
	}
}

// searchRoundTripComposed answers a round-trip query (opts.ReturnDate set) by
// running two one-way searches and composing the results. It reuses
// SearchFlightsWithClient for each leg so every working one-way provider
// contributes; the two sub-searches have distinct singleflight keys (their
// ReturnDate differs from this call's), so there is no self-deadlock.
func searchRoundTripComposed(ctx context.Context, client *batchexec.Client, origin, destination, date string, opts SearchOptions) (*models.FlightSearchResult, error) {
	ctx, stopNearby := withNearbyDays(ctx, client, origin, destination, date, opts)
	defer stopNearby()
	returnDate := opts.ReturnDate

	// Per-leg options are one-way (clear ReturnDate) and must not collapse to a
	// single result before pairing (clear FirstResult).
	legOpts := opts
	legOpts.ReturnDate = ""
	legOpts.FirstResult = false
	// A layover on either way will do, so the pair is held to it, not each leg.
	legOpts.LayoverAt, legOpts.MinLayover = nil, 0
	// The price limit is the round trip's total, held to the pairs below; a leg
	// searched with it would leave no quote to explain an empty result with.
	legOpts.MaxPrice = 0

	// Leg sub-searches run with auto-compose disabled (a single round-trip-level
	// savings pass is attached below) and with the one-way Skiplagged provider
	// suppressed: Skiplagged is queried once as a native round-trip instead (see
	// searchNativeRoundTrip), so two redundant one-way Skiplagged calls would
	// only waste its rate budget. Nor do they ask Google: the round trip's one
	// Google page is the native round-trip page below (withRoundTripLeg).
	legCtx := withRoundTripLeg(disableSkiplaggedOneWay(searchctx.SuppressSavingsPass(ctx)))

	statuses := make([]models.ProviderStatus, 0, 8)

	// Google Flights prices a round-trip as a single native fare (tripType=1, both
	// segments in one request) — one bookable ticket, often with a genuine return
	// discount, which is the superior answer to a round-trip query. It is the
	// round trip's only Google request: the leg searches below skip Google,
	// since a second page seconds later meets Google's bot check (MIK-11488).
	// The round trip ranks in RankingCurrency(opts), as every search does.
	//
	// The legs are priced in the round trip's ranking currency unless the
	// caller named one (MIK-11488 RT.2).
	cur := RankingCurrency(opts)
	if legOpts.Currency == "" {
		legOpts.Currency = cur
	}

	// No search needs another's answer, and each can take many seconds.
	var (
		googleRT, skiplaggedRT, kiwiRT, afklmRT                   []models.FlightResult
		googleStatuses, skiplaggedStatuses, kiwiStatuses, afklmSt []models.ProviderStatus
		outbound, inbound                                         *models.FlightSearchResult
		outErr, inErr                                             error
	)
	together(
		func() {
			googleRT, googleStatuses = searchGoogleNativeRoundTrip(ctx, client, origin, destination, date, returnDate, opts, "")
			fareFound(ctx, opts, googleRT)
		},
		func() {
			oneWay := withoutLateFares(legCtx) // one way's fare is no answer, both ways' are
			together(
				func() { outbound, outErr = searchLeg(oneWay, client, origin, destination, date, legOpts) },
				func() {
					inbound, inErr = searchLeg(oneWay, client, destination, origin, returnDate, legOpts.wayBack())
				},
			)
			if outbound != nil && inbound != nil {
				bothWays := legOpts
				bothWays.MaxPrice = opts.MaxPrice
				fareFound(ctx, bothWays, outbound.Flights, inbound.Flights)
			}
		},
		func() {
			if skiplaggedOneWayDisabled(ctx) {
				return // the savings pass has no time for it; the legs' own mark is on legCtx
			}
			skiplaggedRT, skiplaggedStatuses = searchSkiplaggedNativeRT(legCtx, client, origin, destination, date, returnDate, opts, cur)
		},
		func() {
			kiwiRT, kiwiStatuses = searchKiwiNativeRoundTrip(ctx, client, origin, destination, date, returnDate, opts, cur)
		},
		func() {
			afklmRT, afklmSt = searchAFKLMNativeRoundTrip(ctx, origin, destination, date, returnDate, opts)
		},
	)
	statuses = append(statuses, googleStatuses...)

	var outFlights, inFlights []models.FlightResult
	if outbound != nil {
		outFlights = outbound.Flights
		statuses = append(statuses, prefixLegStatuses("outbound", outbound.ProviderStatuses)...)
	}
	if inbound != nil {
		inFlights = inbound.Flights
		statuses = append(statuses, prefixLegStatuses("inbound", inbound.ProviderStatuses)...)
	}

	// One currency from here on: a leg fare with no rate enters only the
	// counts, never a pair.
	ledger, causes := rowLedger{}, rowCauses{}
	var outNoRate, inNoRate []models.FlightResult
	outFlights, outNoRate = roundTripIngest(ctx, ledger, outFlights, cur, "outbound")
	inFlights, inNoRate = roundTripIngest(ctx, ledger, inFlights, cur, "inbound")
	causes.mark(append(outNoRate, inNoRate...), causeNotConverted)

	// Judge the pairs BEFORE the cap: implausible cheap pairs must not fill the
	// window and push the valid ones out.
	composed, truncated, implComposed := composePlausibleRoundTrips(outFlights, inFlights, opts, origin, destination)
	// Why each leg row that no shown pair uses is left out: its pairs were cut
	// by the cap, else rejected by a plausibility rule.
	// ponytail: pairs again (at most 9 x 9, pure) rather than threading causes
	// through composePlausibleRoundTrips.
	allPairs := composeAllRoundTrips(outFlights, inFlights, opts)
	plausiblePairs, _ := dropImplausible(allPairs, origin, destination, opts.ReturnDate)
	causes.mark(plausiblePairs, causeCap)
	causes.markDrops(allPairs, origin, destination, opts.ReturnDate)

	// Native round-trip pass (Skiplagged, then the Google fares, then Kiwi):
	// providers that price a return as a single fare can beat the sum of two
	// one-ways (a real return discount) and are one bookable ticket. They were asked
	// WITH ReturnDate intact (the legs clear it) and merge their genuine round-trip
	// itineraries into the candidate pool. The cheapest sorts first, so a
	// discounted native fare naturally outranks a more expensive composed pair;
	// FareType keeps the two honestly distinguishable.
	statuses = append(statuses, skiplaggedStatuses...)
	nativeRT := slices.Concat(skiplaggedRT, googleRT)

	// Kiwi likewise prices a round-trip as one native fare (outbound leg at the
	// full return total, return chosen at booking). kiwiEligibleOptions wrongly
	// excluded ReturnDate as unsupported — verified live it is supported — so
	// query it natively too; its discounted returns then compete in the merge.
	statuses = append(statuses, kiwiStatuses...)
	nativeRT = append(nativeRT, kiwiRT...)

	// Opportunistic AFKLM native round-trip on the DEFAULT merge path. Google
	// and Kiwi already supply native round-trip fares above; AFKLM is here for
	// the rail+fly itineraries it alone sells (a train leg from ZYR/ZWE/BRU
	// ticketed as part of the flight) and for both-leg detail on KL/AF metal.
	// Included IFF AFKLM_KEY is set in the environment. This path deliberately
	// reads nothing else — no Keychain, no 1Password, no subprocess — because it
	// runs on every round-trip search whether or not the user asked for AF-KLM
	// (#507). External stores are reachable only via explicit --provider afklm.
	// When unset: silent fast skip (no error, no warning, no latency).
	// Any AFKLM error is non-fatal (log + continue). --provider afklm remains
	// "AFKLM only"; this path only augments the default Google+Kiwi+Skiplagged.
	statuses = append(statuses, afklmSt...)
	nativeRT = append(nativeRT, afklmRT...)

	// Native fares that priced the return "at booking" carry only an outbound
	// leg and their starting round-trip total. They are shown that way: no
	// separately searched return is attached, because its price was never
	// quoted with that fare (nativeWithReturns, MIK-11488).
	if len(nativeRT) > 0 {
		var nativeStatuses []models.ProviderStatus
		nativeRT, nativeStatuses = nativeWithReturns(nativeRT, inFlights)
		statuses = append(statuses, nativeStatuses...)
	}

	// The native fares never went through the one-way pass: judge them (return
	// date, return before arrival, direction) before they join the capped merge,
	// for the same reason as the pairs above.
	nativeRT, nativeUnranked := roundTripIngest(ctx, ledger, nativeRT, cur, "native")
	// The stops filter reaches native fares too, per direction (RT.5); before,
	// only Google's were filtered.
	nativeRT = filterNativeStops(nativeRT, opts.MaxStops, causes)
	nativeUnranked = filterNativeStops(nativeUnranked, opts.MaxStops, causes)
	nativeRT = FilterByLongLayover(nativeRT, opts.MinLayover, opts.LayoverAt)
	nativeUnranked = FilterByLongLayover(nativeUnranked, opts.MinLayover, opts.LayoverAt)
	causes.markDrops(nativeRT, origin, destination, returnDate)
	causes.markDrops(nativeUnranked, origin, destination, returnDate)
	nativeRT, implNative := dropImplausible(nativeRT, origin, destination, returnDate)
	// The price limit is the round trip's total: it is held to the composed pairs
	// before the cap and here to every source's native fare, in the ranking
	// currency. The note counts the plausible candidates before the limit.
	budgetPool := slices.Concat(plausiblePairs, nativeRT)
	nativeRT = withinBudget(nativeRT, opts)
	// A fare left unranked is checked the same way before it is shown apart.
	nativeUnranked, implUnranked := dropImplausible(nativeUnranked, origin, destination, returnDate)
	unranked := unrankedSection(nativeUnranked)
	// Plausible fares not shown were cut by a limit (marks never overwrite).
	causes.mark(nativeRT, causeCap)
	causes.mark(nativeUnranked, causeUnrankedLimit)

	if len(nativeRT) > 0 {
		merged := make([]models.FlightResult, 0, len(nativeRT)+len(composed))
		merged = append(merged, nativeRT...)
		merged = append(merged, composed...)
		sortFlightResults(merged, opts.SortBy)
		if len(merged) > roundTripMaxResults {
			earliest := ""
			if opts.hasTimeWindow() {
				earliest = "00:00" // every row already fits its own windows
			}
			merged = capRoundTripRows(merged, earliest, "", roundTripMaxResults)
			truncated = true
		}
		composed = merged
	}

	// Counts: the pairs and native fares dropped here, plus those the two one-way
	// leg searches already recorded.
	stageDrops := sumDrops(implComposed, implNative, implUnranked)
	implausible := sumDrops(stageDrops, droppedOf(outbound), droppedOf(inbound))

	upstreamAnswered := models.ComputeCompleteness(statuses).Succeeded > 0
	statuses = append(statuses, noteDroppedPairs(
		roundTripComposerStatus(len(outFlights), len(inFlights), len(composed), truncated, upstreamAnswered),
		len(composed)+len(unranked), totalDrops(stageDrops)))
	noteUnconvertible(&statuses[len(statuses)-1], composed, unranked, cur)
	noteRoundTripRows(&statuses[len(statuses)-1], ledger, causes, composed, unranked)

	// Fares shown apart are an answer: only with neither ranked nor unranked
	// fares left do the leg errors decide the result.
	if len(composed) == 0 && len(unranked) == 0 && (outErr != nil || inErr != nil) {
		// When a leg failed because providers were rate-limited / blocked /
		// unavailable (a typed, retryable upstream condition), report a
		// rate_limited status and a retryable, user-facing message — NEVER the
		// legacy "unexpected flight data format" string (#198 + #228). A genuine
		// parse bug or other hard failure still falls through to joinLegErrors.
		if legErrorsRateLimited(outErr, inErr) {
			const msg = "flight providers are rate-limiting or temporarily unavailable; retry in ~60s"
			statuses = append(statuses, models.ProviderStatus{
				ID:      "roundtrip_composer_upstream",
				Name:    "Round-trip composer (upstream)",
				Status:  models.StatusRateLimited,
				Error:   msg,
				FixHint: "retry in ~60s, or search each direction one-way",
			})
			err := fmt.Errorf("%s: %w", msg, models.ErrRateLimited)
			failed := &models.FlightSearchResult{
				Error:            msg,
				TripType:         "round_trip",
				ProviderStatuses: statuses,
				Completeness:     models.ComputeCompleteness(statuses),
			}
			failed.ImplausibleDropped = implausible
			return failed, err
		}
		err := joinLegErrors(outErr, inErr)
		failed := &models.FlightSearchResult{
			Error:            err.Error(),
			TripType:         "round_trip",
			ProviderStatuses: statuses,
			Completeness:     models.ComputeCompleteness(statuses),
		}
		failed.ImplausibleDropped = implausible
		return failed, err
	}

	result := &models.FlightSearchResult{
		Success:          true,
		Count:            len(composed),
		TripType:         "round_trip",
		Flights:          composed,
		ProviderStatuses: statuses,
		Completeness:     models.ComputeCompleteness(statuses),
	}
	result.ImplausibleDropped = implausible
	result.UnrankedFares = unranked
	result.UnrankedOmitted = len(nativeUnranked) - len(unranked)
	result.BudgetNote = budgetNote(opts, cur, plausibleDistinct(budgetPool, origin, destination, returnDate), len(composed))
	// Round-trip-level savings pass (split / throwaway / hidden-city become
	// applicable once ReturnDate is known). Uses the original ctx so it is not
	// suppressed by the leg-level disable above.
	// The pass runs with the leg marker: the round trip's one Google page is
	// spent, so the pass's own searches ask the other sources only.
	attachFlightHackSaving(withRoundTripLeg(ctx), result, origin, destination, date, opts)
	return result, nil
}

// composePlausibleRoundTrips pairs the cheapest priced outbound options with the
// cheapest priced inbound options into combined itineraries, summing prices and
// concatenating legs, drops the pairs that contradict themselves, and only then
// applies the result cap, so implausible cheap pairs can never fill the window
// and push valid ones out. The slice is sorted cheapest-total first and bounded
// to roundTripMaxResults; truncated reports whether more pairings existed than
// were returned; dropped counts the implausible pairs per reason. The pairing is
// a pure function (no I/O), so it is unit-tested deterministically.
func composePlausibleRoundTrips(outbound, inbound []models.FlightResult, opts SearchOptions, origin, destination string) (composed []models.FlightResult, truncated bool, dropped map[string]int) {
	all, dropped := dropImplausible(composeAllRoundTrips(outbound, inbound, opts), origin, destination, opts.ReturnDate)
	// The limit is the pair's total, held before the cap: when the result is
	// sorted by something other than price, over-limit pairs must not take the
	// places of the ones within it.
	composed, truncated = capRoundTrips(withinBudget(all, opts))
	return composed, truncated, dropped
}

// composeAllRoundTrips is every pairing, cheapest total first, with no cap, so a
// caller can judge them before the cap decides which survive.
func composeAllRoundTrips(outbound, inbound []models.FlightResult, opts SearchOptions) []models.FlightResult {
	out := legShortlist(outbound, opts)
	in := legShortlist(inbound, opts)
	if len(out) == 0 || len(in) == 0 {
		return nil
	}

	// A search that names its ranking currency pairs only legs in it.
	named := strings.TrimSpace(opts.RankingCurrency)
	if named == "" {
		named = strings.TrimSpace(opts.Currency)
	}

	all := make([]models.FlightResult, 0, len(out)*len(in))
	for _, o := range out {
		for _, i := range in {
			// Only pair like-priced legs. Both directions are normalised to the
			// ranking currency upstream, so a mismatch means one leg could not be
			// converted; summing across currencies would fabricate a total. (A leg
			// with no currency never gets here: topPricedFlights drops it.)
			if !strings.EqualFold(o.Currency, i.Currency) ||
				(named != "" && !strings.EqualFold(o.Currency, named)) {
				continue
			}
			all = append(all, composeItinerary(o, i))
		}
	}
	if len(all) == 0 {
		return nil
	}

	all = FilterByLongLayover(all, opts.MinLayover, opts.LayoverAt)
	sortFlightResults(all, opts.SortBy)
	return all
}

// capRoundTrips bounds sorted pairings to roundTripMaxResults and reports
// whether more existed.
func capRoundTrips(all []models.FlightResult) (composed []models.FlightResult, truncated bool) {
	if len(all) > roundTripMaxResults {
		return capRoundTripRows(all, "", "", roundTripMaxResults), true
	}
	return all, false
}

// composeItinerary combines one outbound and one inbound one-way option into a
// single round-trip FlightResult: legs concatenated outbound-then-inbound, price
// and duration summed, stops summed. The result is flagged as two separate
// tickets via a warning and a composed provider label. Each leg is tagged with
// its Direction ("outbound"/"inbound") so consumers can tell the return legs
// apart in the otherwise-flat Legs slice (return-ticket data, not just one-way).
func composeItinerary(out, in models.FlightResult) models.FlightResult {
	legs := make([]models.FlightLeg, 0, len(out.Legs)+len(in.Legs))
	legs = append(legs, taggedLegs(out.Legs, "outbound")...)
	legs = append(legs, taggedLegs(in.Legs, "inbound")...)

	warnings := []string{"composed round-trip: outbound and inbound are two separate one-way tickets, booked independently"}
	warnings = append(warnings, out.Warnings...)
	warnings = append(warnings, in.Warnings...)

	pair := models.FlightResult{
		Price:    out.Price + in.Price,
		Currency: out.Currency,
		Duration: out.Duration + in.Duration,
		Stops:    out.Stops + in.Stops,
		Provider: composedProviderLabel(out.Provider, in.Provider),
		FareType: models.FareSplitTickets,
		Legs:     legs,
		Warnings: warnings,
	}
	// Both legs' row ids, so a leg shown in two pairs is counted once.
	pair.SourceRows = append(slices.Clone(out.SourceRows), in.SourceRows...)
	// A pair ranks by its all-in cost when a leg has one, like a single fare.
	if out.ComparablePrice > 0 || in.ComparablePrice > 0 {
		pair.ComparablePrice = out.PriceForRanking() + in.PriceForRanking()
	}
	return pair
}

// taggedLegs returns a copy of legs with each leg's Direction set, leaving the
// source slice untouched (the one-way leg results are cached/shared upstream, so
// mutating them in place would leak the round-trip tag into a one-way response).
func taggedLegs(legs []models.FlightLeg, direction string) []models.FlightLeg {
	out := make([]models.FlightLeg, len(legs))
	for i, leg := range legs {
		leg.Direction = direction
		out[i] = leg
	}
	return out
}

// composedProviderLabel builds a transparent provider label for a composed
// round-trip, e.g. "composed (Google Flights + Ryanair)".
func composedProviderLabel(outbound, inbound string) string {
	if outbound == "" {
		outbound = "unknown"
	}
	if inbound == "" {
		inbound = "unknown"
	}
	return fmt.Sprintf("composed (%s + %s)", outbound, inbound)
}

// legShortlist is the cheapest legs of one direction. With a layover filter the
// cheapest fitting legs come on top of the cheapest others: one fitting leg
// makes the pair fit.
func legShortlist(legs []models.FlightResult, opts SearchOptions) []models.FlightResult {
	if opts.MinLayover == 0 && len(opts.LayoverAt) == 0 {
		return topPricedFlights(legs, roundTripLegCandidates)
	}
	var fitting, others []models.FlightResult
	for _, leg := range legs {
		if len(FilterByLongLayover([]models.FlightResult{leg}, opts.MinLayover, opts.LayoverAt)) > 0 {
			fitting = append(fitting, leg)
		} else {
			others = append(others, leg)
		}
	}
	return append(topPricedFlights(fitting, roundTripLegCandidates), topPricedFlights(others, roundTripLegCandidates)...)
}

// topPricedFlights returns up to n cheapest flights that carry a usable price
// (Price > 0 and a currency), and after them the cheapest nonstop when none of
// the n is one. Unpriced options are excluded so a composed total
// is never a sum that includes a zero.
func topPricedFlights(flights []models.FlightResult, n int) []models.FlightResult {
	priced := make([]models.FlightResult, 0, len(flights))
	for _, f := range flights {
		if f.Price > 0 && f.PriceForRanking() > 0 && f.Currency != "" {
			priced = append(priced, f)
		}
	}
	sort.SliceStable(priced, func(i, j int) bool {
		return compareFlightPrices(priced[i].PriceForRanking(), priced[j].PriceForRanking()) < 0
	})
	if len(priced) <= n {
		return priced
	}
	nonstop := func(f models.FlightResult) bool { return nonstopWays(f) > 0 }
	top := priced[:n:n]
	if !slices.ContainsFunc(top, nonstop) {
		if i := slices.IndexFunc(priced, nonstop); i >= 0 {
			top = append(top, priced[i])
		}
	}
	return top
}

// prefixLegStatuses namespaces a leg's per-provider statuses by direction so a
// round-trip response shows, e.g., "outbound:google_flights" distinctly from
// "inbound:google_flights".
func prefixLegStatuses(direction string, statuses []models.ProviderStatus) []models.ProviderStatus {
	out := make([]models.ProviderStatus, 0, len(statuses))
	for _, s := range statuses {
		s.ID = direction + ":" + s.ID
		s.Name = direction + " " + s.Name
		out = append(out, s)
	}
	return out
}

// roundTripComposerStatus reports the composition step itself so callers can see
// how many one-way options fed the pairing and whether the output was bounded.
// The composer is not a provider: when no upstream provider answered it is
// "skipped", so it neither counts as an answer nor as a failure (MIK-8088) and
// an all-failed search reads as blocked rather than partial.
func roundTripComposerStatus(outCount, inCount, composedCount int, truncated, upstreamAnswered bool) models.ProviderStatus {
	status := models.ProviderStatus{
		ID:      "roundtrip_composer",
		Name:    "Round-trip composer",
		Status:  models.StatusOK,
		Results: composedCount,
	}
	if !upstreamAnswered {
		status.Status = models.StatusSkipped
		status.Error = "skipped: no upstream provider answered"
		return status
	}
	if composedCount == 0 {
		status.Status = models.StatusCheckedNoHit
		status.Error = fmt.Sprintf("no priced pairing (outbound priced options=%d, inbound priced options=%d)", outCount, inCount)
		status.FixHint = "try different dates, or search each direction one-way"
		return status
	}
	if truncated {
		status.FixHint = fmt.Sprintf("the ranked list reached its limit of %d round trips; more fares exist (search each direction one-way for the full list)", roundTripMaxResults)
	}
	return status
}

// noteDroppedPairs corrects the composer status when the plausibility pass
// removed every candidate: "no priced pairing" would blame the dates when the
// fares existed and were dropped.
func noteDroppedPairs(status models.ProviderStatus, kept, dropped int) models.ProviderStatus {
	if kept == 0 && dropped > 0 && status.Status == models.StatusCheckedNoHit {
		status.Error = fmt.Sprintf("all %d round-trip fares were dropped as implausible (see implausible_dropped)", dropped)
		status.FixHint = "try different dates, or search each direction one-way"
	}
	return status
}

// legErrorsRateLimited reports whether the round-trip leg failures were caused by
// a typed, retryable upstream rate-limit/block/unavailable condition
// (models.ErrRateLimited) rather than a genuine parse bug or hard error. It
// returns true when at least one present leg error carries the rate-limit signal
// and none of the present leg errors is a non-rate-limit failure — i.e. the legs
// failed ONLY because providers were rate-limited. This is the gate that lets the
// composer emit a soft, retryable status instead of a hard failure.
func legErrorsRateLimited(outErr, inErr error) bool {
	sawRateLimit := false
	for _, e := range []error{outErr, inErr} {
		if e == nil {
			continue
		}
		if !errors.Is(e, models.ErrRateLimited) {
			return false
		}
		sawRateLimit = true
	}
	return sawRateLimit
}

// joinLegErrors combines outbound/inbound errors into one, labelling each side.
func joinLegErrors(outErr, inErr error) error {
	switch {
	case outErr != nil && inErr != nil:
		return fmt.Errorf("outbound: %w; inbound: %v", outErr, inErr)
	case outErr != nil:
		return fmt.Errorf("outbound: %w", outErr)
	default:
		return fmt.Errorf("inbound: %w", inErr)
	}
}
