package flights

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/MikkoParkkola/trvl/internal/batchexec"
	"github.com/MikkoParkkola/trvl/internal/cache"
	"github.com/MikkoParkkola/trvl/internal/fareintel"
	"github.com/MikkoParkkola/trvl/internal/flights/afklm"
	"github.com/MikkoParkkola/trvl/internal/models"
	"github.com/MikkoParkkola/trvl/internal/searchctx"
	"golang.org/x/sync/singleflight"
)

// flightGroup deduplicates concurrent in-flight searches with identical parameters.
// Only truly concurrent requests are coalesced; the existing cache layer handles
// TTL-based reuse between sequential calls.
var flightGroup singleflight.Group

const sharedFlightSearchTimeout = 30 * time.Second

// DefaultClient returns a shared batchexec.Client for the flights package.
// The client is created once and reused across all requests, enabling
// connection reuse and shared rate limiting.
func DefaultClient() *batchexec.Client {
	return batchexec.SharedClient()
}

// SearchOptions configures a flight search.
type SearchOptions struct {
	ReturnDate string            // Return date for round-trip (YYYY-MM-DD); empty = one-way
	CabinClass models.CabinClass // Cabin class (default: Economy)
	MaxStops   models.MaxStops   // Maximum stops filter
	SortBy     models.SortBy     // Result sort order
	Airlines   []string          // Restrict to these airline IATA codes
	Adults     int               // Number of adult passengers (default: 1)

	// DepartureFlexDays / ReturnFlexDays enable Kiwi's flexible-date search
	// (cheapest within +/- N days). Range 0-3; values are clamped. 0 = exact.
	DepartureFlexDays int
	kiwiStays         *kiwiStays // a range of departure days and nights in one Kiwi search
	ReturnFlexDays    int

	// Currency forces Google Flights to return prices in this currency by
	// setting the gl= (geolocation) query parameter. When empty, no gl= is
	// added and Google uses IP-based geolocation (which may return RUB, PLN,
	// etc. depending on the user's IP). This is used by the optimizer to
	// ensure all candidates are priced in the same currency (EUR).
	Currency string

	// RankingCurrency is the currency every fare is converted to, compared in,
	// held to MaxPrice in and shown in. It never reaches Google's market
	// parameter. Empty means Currency, else the user's display currency
	// preference, else EUR (see RankingCurrency).
	RankingCurrency string

	// Server-side filters passed to Google Flights batchexecute.
	MaxPrice    int // Max price in whole currency units (0 = no limit)
	MaxDuration int // Max total flight duration in minutes (0 = no limit)
	CarryOnBags int // Carry-on bags filter (0 = no filter, 1+ = require N carry-on bags included)
	CheckedBags int // Checked bags filter (0 = no filter, 1+ = require N checked bags included)
	// Wire format at outer[1][10] is []any{carryOn, checked} — verified via live probe.
	// Scalar int returns 400 Bad Request; array is required.
	ExcludeBasic  bool       // Exclude basic economy fares
	LayoverAt     []string   // Airports a layover must be at; empty = any
	MinLayover    int        // Shortest layover in minutes that counts as one (0 = any)
	Alliances     []string   // Alliance filter; e.g. ["STAR_ALLIANCE", "ONEWORLD", "SKYTEAM"]
	DepartAfter   string     // Earliest departure time "HH:MM" (e.g. "06:00")
	DepartBefore  string     // Latest departure time "HH:MM" (e.g. "22:00")
	Arrive        TimeWindow // Landing time of the way out, or of a one-way trip
	ReturnDepart  TimeWindow // Departure time of the way back
	ReturnArrive  TimeWindow // Landing time of the way back
	LessEmissions bool       // Only show flights with less emissions

	// Client-side post-filters (applied after server response).
	RequireCheckedBag bool // Only show flights with ≥1 free checked bag
	FirstResult       bool // Return only the first flight with Price > 0 after sorting

	// NoHacks opts out of the auto-composed travel-hacks savings engine. The
	// engine is ON by default: a normal search also surfaces the single best
	// cheaper synthesized option (hidden-city, positioning, split, multimodal,
	// …) in result.HackSaving. Set NoHacks to run a pure naive search.
	NoHacks bool

	// SuppressedHacks lists categories (from profile) to avoid injecting as
	// bookable candidates. Checked in post-policy; advisory path may still run.
	SuppressedHacks []string

	// Stealth opts into the operator-authorized stealth transport for the
	// Google Flights fetch. It is DEFAULT OFF (zero value). Even when true,
	// stealth activates ONLY for a request whose host is on the operator
	// allowlist (TRVL_STEALTH_ALLOWLIST); a requested-but-unauthorized host
	// runs the normal path and logs a single refusal line. See internal/stealth.
	Stealth bool

	// suppressAFKLM tells the native round-trip path to skip AFKLM inclusion
	// for this sub-search. SearchMultiAirport sets it on the fanout sub-options
	// (not the primary) so the 1-QPS/100-req-day AFKLM quota is spent at most
	// once per logical search. Threaded via a copied SearchOptions rather than a
	// mutated package global (which raced under concurrent SearchMultiAirport
	// calls). Unexported: internal fanout control, not a user-facing knob.
	suppressAFKLM bool

	// Dependency-injection seams (unexported: test-only wiring, not user knobs).
	// They replace the mutable package-level globals that tests previously
	// swapped in place — swapping a shared global races the moment two searches
	// run concurrently (the exact class of bug PR #476/#477 fixed for AFKLM).
	// Threading them through the per-call SearchOptions gives each search its own
	// isolated wiring, so there is no shared mutable provider seam left to race.
	//
	// afklmNewProvider overrides the AFKLM constructor used by the native
	// round-trip merge; nil falls back to afklm.NewProvider (production default).
	afklmNewProvider func() (*afklm.AFKLMProvider, error)

	// ProviderTimeout is each provider's time budget in the concurrent fan-out;
	// zero uses TRVL_PROVIDER_TIMEOUT, else 20 s.
	ProviderTimeout time.Duration
	// afklmTestFlights injects synthetic AFKLM round-trip results so the
	// default-merge inclusion can be exercised without a real client or network.
	afklmTestFlights []models.FlightResult
	// wizzHost / transaviaHost override the provider base URL (tests point them
	// at an httptest server). Empty means the real production host.
	wizzHost      string
	transaviaHost string
	// SearchOverride replaces the real flight search for this single call.
	// Nil (the default) runs the production search. This is the same
	// dependency-injection pattern used for the AFKLM/Wizz Air/Transavia
	// seams above (see commit "inject provider and host seams through
	// SearchOptions"), extended to the top-level search entry point so
	// callers in OTHER packages — today internal/hacks' positioning and
	// open-jaw detectors — can inject synthetic results for tests without
	// mutating a shared package-level function variable. Each call carries
	// its own override value, so concurrent detector/test calls never race
	// on shared mutable state the way the old package-level var did.
	SearchOverride SearchFunc
}

// SearchFunc matches the signature of SearchFlights. It is the type of
// SearchOptions.SearchOverride and lets external packages inject a
// replacement search implementation per call.
type SearchFunc func(ctx context.Context, origin, destination, date string, opts SearchOptions) (*models.FlightSearchResult, error)

// Party is the number of travellers every fare of this search is for, never
// below 1.
func (o SearchOptions) Party() int { return max(o.Adults, 1) }

// defaults fills in zero-value fields with sensible defaults.
func (o *SearchOptions) defaults() {
	if o.Adults <= 0 {
		o.Adults = 1
	}
	if o.CabinClass == 0 {
		o.CabinClass = models.Economy
	}
}

// SearchFlights searches for flights from origin to destination on the given date.
//
// origin and destination are IATA airport codes (e.g. "HEL", "NRT").
// date is the departure date as "YYYY-MM-DD".
//
// Returns a FlightSearchResult with parsed flight options, or an error.
// Uses a shared default client for connection reuse and rate limiting.
func SearchFlights(ctx context.Context, origin, destination, date string, opts SearchOptions) (*models.FlightSearchResult, error) {
	return SearchFlightsWithClient(ctx, DefaultClient(), origin, destination, date, opts)
}

// flightSearchKey builds the options part of flightQueryKey from the search parameters.
//
// suppressAFKLM is part of the key because it changes which providers a result
// includes. Today the one-way singleflight path never sees it set (it is only
// applied on the round-trip branch, which returns before this key is built), so
// including it is a no-op for current callers. It is keyed anyway so that if a
// future change ever routes a suppressed sub-search through singleflight, an
// AFKLM-suppressed and an AFKLM-included request cannot collide on one cache
// entry and serve each other's results.
func flightSearchKey(origin, destination, date string, opts SearchOptions) string {
	return fmt.Sprintf("flight|%s|%s|%s|%s|%d|%d|%d|%d|%d|%d|%d|%d|%s|%s|%s|%v|%v|%v|%s|%s|%s|%v|%s|%v|%v|%v|%s|%d",
		origin, destination, date, opts.ReturnDate,
		opts.CabinClass, opts.MaxStops, opts.SortBy, opts.Adults,
		opts.MaxPrice, opts.MaxDuration, opts.CarryOnBags, opts.CheckedBags,
		opts.Currency, opts.RankingCurrency, canonicalStringSlice(opts.Airlines),
		opts.ExcludeBasic, opts.LessEmissions, opts.RequireCheckedBag,
		canonicalStringSlice(opts.Alliances), opts.DepartAfter, opts.DepartBefore,
		opts.suppressAFKLM, providerTimeoutKey(opts.ProviderTimeout),
		opts.Arrive, opts.ReturnDepart, opts.ReturnArrive,
		canonicalStringSlice(opts.LayoverAt), opts.MinLayover,
	)
}

func canonicalStringSlice(values []string) string {
	if len(values) == 0 {
		return ""
	}
	sorted := append([]string(nil), values...)
	sort.Strings(sorted)
	return strings.Join(sorted, ",")
}

// searchFlightsWithClient is SearchFlightsWithClient without the savings-pass
// memo.
func searchFlightsWithClient(ctx context.Context, client *batchexec.Client, origin, destination, date string, opts SearchOptions) (*models.FlightSearchResult, error) {
	// A per-call override takes over entirely, bypassing validation, caching,
	// and every provider — the same contract the old package-level function
	// variables in internal/hacks gave test callers, but carried as ordinary
	// call data instead of shared mutable state. See SearchOptions.SearchOverride.
	if opts.SearchOverride != nil {
		return opts.SearchOverride(ctx, origin, destination, date, opts)
	}

	opts.defaults()

	if origin == "" || destination == "" || date == "" {
		return &models.FlightSearchResult{
			Error: "origin, destination, and date are required",
		}, fmt.Errorf("origin, destination, and date are required")
	}
	if client == nil {
		return &models.FlightSearchResult{
			Error: "client is required",
		}, fmt.Errorf("client is required")
	}

	// Round-trip fans out to native round-trip fares (Google, Skiplagged — priced
	// as a single, often discounted return) AND composition (two one-way searches
	// paired, covering cross-carrier combos), merged cheapest-first. The native
	// Google path is queried inside searchRoundTripComposed; the composition leg
	// sub-searches re-enter this function with ReturnDate cleared (one-way path).
	if opts.ReturnDate != "" {
		return labelFlightLinks(searchRoundTripComposed(ctx, client, origin, destination, date, opts))
	}

	key := flightQueryKey(ctx, client, origin, destination, date, opts)
	result, err := doFlightSearchSingleflight(ctx, key, func(sharedCtx context.Context) (*models.FlightSearchResult, error) {
		// Labelled before the result is shared, so every caller gets the links
		// already labelled and nothing writes to a shared result later.
		return labelFlightLinks(flightsCore(sharedCtx, client, origin, destination, date, opts))
	})

	// Speculative prefetch: warm the cache for the likely next query (return leg
	// and +/-1 day around this date). Best-effort and non-blocking — it never
	// affects the result we just computed. Disabled inside prefetch-spawned and
	// round-trip leg calls so it cannot recurse.
	maybePrefetchFlights(ctx, client, origin, destination, date, opts)

	return result, err
}

// --- Negative-result cache + speculative prefetch (innovation #4) ---------

// flightNegCacheTTL bounds how long a clean "no flights" from a point-to-point
// carrier suppresses re-querying that carrier for the same search. Short
// enough that a newly opened route surfaces within half an hour.
const flightNegCacheTTL = 30 * time.Minute

// flightNegCache remembers clean "no flights" answers from the direct
// point-to-point carriers, keyed by carrier, route, exact date and party size
// (flightNegKey). Errors, timeouts and skips are never remembered. On by
// default; set TRVL_NEGCACHE=0 to disable.
var flightNegCache = cache.NewNegativeCache(flightNegCacheTTL)

func negCacheEnabled() bool {
	return envBool("TRVL_NEGCACHE", true)
}

// flightPrefetchEnabled gates speculative prefetch. Off by default: prefetch
// adds provider load (extra background searches), so it is opt-in via
// TRVL_PREFETCH=1.
func flightPrefetchEnabled() bool {
	return envBool("TRVL_PREFETCH", false)
}

// envBool parses a boolean env var, returning def when unset / unparseable.
func envBool(name string, def bool) bool {
	raw := strings.TrimSpace(os.Getenv(name))
	if raw == "" {
		return def
	}
	v, err := strconv.ParseBool(raw)
	if err != nil {
		return def
	}
	return v
}

// flightPrefetchTarget is one likely-next one-way search to warm.
type flightPrefetchTarget struct {
	origin      string
	destination string
	date        string
}

// flightPrefetchTargets computes the likely-next one-way searches to warm given
// a just-completed one-way search: the return leg (reverse route, +7 days) plus
// the two adjacent days (date plus one, date minus one) on the same route. Pure
// and deterministic; targets that cannot be derived (unparseable date) are
// omitted.
func flightPrefetchTargets(origin, destination, date string) []flightPrefetchTarget {
	var targets []flightPrefetchTarget
	t, err := models.ParseDate(date)
	if err != nil {
		return targets
	}
	plus1 := t.AddDate(0, 0, 1).Format("2006-01-02")
	minus1 := t.AddDate(0, 0, -1).Format("2006-01-02")
	ret := t.AddDate(0, 0, 7).Format("2006-01-02")
	targets = append(targets,
		flightPrefetchTarget{origin: destination, destination: origin, date: ret}, // return leg
		flightPrefetchTarget{origin: origin, destination: destination, date: plus1},
		flightPrefetchTarget{origin: origin, destination: destination, date: minus1},
	)
	return targets
}

// flightPrefetchConcurrency bounds simultaneous prefetch searches so warming
// never opens an unbounded number of upstream connections.
const flightPrefetchConcurrency = 2

// flightPrefetchFn performs a single warm search. It is a seam so tests can
// observe prefetch without hitting the network. The default warms the shared
// client cache via the normal one-way search path, with prefetch disabled on the
// detached context to prevent recursion. Assigned in init to break the static
// initialization cycle with SearchFlightsWithClient.
var flightPrefetchFn func(ctx context.Context, client *batchexec.Client, t flightPrefetchTarget, opts SearchOptions)

func init() {
	flightPrefetchFn = func(ctx context.Context, client *batchexec.Client, t flightPrefetchTarget, opts SearchOptions) {
		_, _ = SearchFlightsWithClient(ctx, client, t.origin, t.destination, t.date, opts)
	}
}

// maybePrefetchFlights dispatches best-effort speculative prefetch. It returns
// immediately; warming runs in the background where a prefetch failure (panic
// included) can never affect the primary search.
func maybePrefetchFlights(ctx context.Context, client *batchexec.Client, origin, destination, date string, opts SearchOptions) {
	if !flightPrefetchEnabled() || prefetchDisabled(ctx) || opts.ReturnDate != "" {
		return
	}
	targets := flightPrefetchTargets(origin, destination, date)
	if len(targets) == 0 {
		return
	}

	// Warm one-way legs only, without the heavy hacks engine: prefetch fills the
	// cache, it does not need to compute savings.
	warmOpts := opts
	warmOpts.ReturnDate = ""
	warmOpts.NoHacks = true

	go runFlightPrefetch(ctx, client, targets, warmOpts)
}

// runFlightPrefetch warms the given targets with bounded concurrency. Each warm
// is isolated: a panic in one never affects its peers nor the caller. Kept as a
// single unexported function so tests can drive it directly with a fake
// flightPrefetchFn.
func runFlightPrefetch(parent context.Context, client *batchexec.Client, targets []flightPrefetchTarget, opts SearchOptions) {
	detached, cancel := searchctx.DetachedWithin(parent, sharedFlightSearchTimeout)
	defer cancel()
	prefetchCtx := context.WithValue(detached, prefetchCtxKey{}, struct{}{})

	sem := make(chan struct{}, flightPrefetchConcurrency)
	var wg sync.WaitGroup
	for _, t := range targets {
		wg.Add(1)
		sem <- struct{}{}
		go func(t flightPrefetchTarget) {
			defer wg.Done()
			defer func() { <-sem }()
			defer func() { _ = recover() }() // best-effort: never propagate
			flightPrefetchFn(prefetchCtx, client, t, opts)
		}(t)
	}
	wg.Wait()
}

func doFlightSearchSingleflight(ctx context.Context, key string, fn func(context.Context) (*models.FlightSearchResult, error)) (*models.FlightSearchResult, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	key, limit := searchctx.ForCaller(ctx, key, sharedFlightSearchTimeout+pageWaitRoom(ctx))
	ch := flightGroup.DoChan(key, func() (any, error) {
		sharedCtx, cancel := searchctx.DetachedWithin(ctx, limit)
		defer cancel()
		return fn(sharedCtx)
	})

	select {
	case <-ctx.Done():
		// The first caller may time out before the shared worker returns and
		// singleflight evicts the key. Forget it now so a fresh caller does not
		// attach to an already-doomed execution.
		flightGroup.Forget(key)
		return nil, ctx.Err()
	case res := <-ch:
		return sharedFlightResult(res.Val, res.Err)
	}
}

// flightsCore is the shared search's worker; the memo and in-flight sharing
// tests count its runs, since a savings pass no longer asks Google (RT.7).
var flightsCore = searchFlightsCore

// askGooglePage is SearchGooglePage; tests replace it.
var askGooglePage = SearchGooglePage

// searchFlightsCore performs the actual flight search without singleflight wrapping.
func searchFlightsCore(ctx context.Context, client *batchexec.Client, origin, destination, date string, opts SearchOptions) (*models.FlightSearchResult, error) {
	ctx, stopNearby := withNearbyDays(ctx, client, origin, destination, date, opts)
	defer stopNearby()
	// Google Flights gets the per-provider deadline too when one is set; without
	// one it stays bounded by the whole-search budget only, as before.
	googleCtx, cancelGoogle := googlePageCtx(ctx, client, opts.ProviderTimeout)
	defer cancelGoogle()
	// Only a search that may spend its action's one Google page asks Google
	// (googleEligible). A prefetch warm, a date-sweep day, a round-trip leg or
	// the savings pass does not; the singleflight key carries that
	// (callerFlagsKey), so such a result is never served to the primary.
	warm := !googleEligible(ctx)
	var googleResult *models.FlightSearchResult
	var googleErr error
	askGoogle := func() {
		if !warm {
			googleResult, googleErr = askGooglePage(googleCtx, client, origin, destination, date, opts)
			// Not asked, not failed: the action's one page went to another search,
			// or another page went out too short a time ago.
			warm = pageNotSent(googleErr)
		}
		// A pair of a typed list reads its share of the action's one list page.
		if res, ok, err := listPageFor(ctx, origin, destination, date, opts.ReturnDate); ok {
			googleResult, googleErr = res, err
			warm = pageNotSent(err)
		}
		if googleErr == nil && googleResult != nil {
			fareFound(ctx, opts, googleResult.Flights)
		}
	}
	// The other sources are asked in the currency the search ranks in, so they
	// run at the same time as Google and as each other, with bounded parallelism,
	// per-provider timeout, and failure isolation. Outcomes are returned in task
	// order so the merged status list and downstream merge stay deterministic
	// regardless of completion order.
	currency := RankingCurrency(opts)
	tasks := []providerTask{
		kiwiTask(ctx, client, origin, destination, date, currency, opts),
		{name: "skiplagged", local: !skiplaggedSearchEligible(client, opts), run: func(ctx context.Context) providerOutcome {
			return runSkiplaggedProvider(ctx, client, origin, destination, date, opts)
		}},
		carrierTask("ryanair", ryanairSearchEligible(client, opts), origin, destination, date, opts.Adults, func(ctx context.Context) providerOutcome {
			return runRyanairProvider(ctx, client, origin, destination, date, currency, opts)
		}),
		carrierTask("wizzair", wizzairSearchEligible(client, opts), origin, destination, date, opts.Adults, func(ctx context.Context) providerOutcome {
			return runWizzairProvider(ctx, client, origin, destination, date, currency, opts)
		}),
		carrierTask("transavia", transaviaSearchEligible(client, opts), origin, destination, date, opts.Adults, func(ctx context.Context) providerOutcome {
			return runTransaviaProvider(ctx, client, origin, destination, date, currency, opts)
		}),
		carrierTask("easyjet", easyjetSearchEligible(client, opts), origin, destination, date, opts.Adults, func(ctx context.Context) providerOutcome {
			return runEasyjetProvider(ctx, client, origin, destination, date, currency, opts)
		}),
		carrierTask("vueling", vuelingSearchEligible(client, opts), origin, destination, date, opts.Adults, func(ctx context.Context) providerOutcome {
			return runVuelingProvider(ctx, client, origin, destination, date, currency, opts)
		}),
		carrierTask("norwegian", norwegianSearchEligible(client, opts), origin, destination, date, opts.Adults, func(ctx context.Context) providerOutcome {
			return runNorwegianProvider(ctx, client, origin, destination, date, currency, opts)
		}),
	}
	var outcomes []providerOutcome
	together(askGoogle, func() {
		outcomes = runProviderTasks(ctx, tellingFares(ctx, opts, tasks), providerConcurrencyLimit, EffectiveProviderTimeout(opts.ProviderTimeout))
	})
	googleSucceeded := googleErr == nil && !warm

	var googleFlights []models.FlightResult
	if googleSucceeded && googleResult != nil {
		googleFlights = googleResult.Flights
	}

	googleStatus := models.ProviderStatus{ID: "google_flights", Name: "Google Flights"}
	switch {
	case warm:
		googleStatus.Status = models.StatusSkipped
		googleStatus.Error = googleSkipNote(ctx, googleErr)
	case googleSucceeded:
		googleStatus.Status = okOrNoHit(len(googleFlights))
		googleStatus.Results = len(googleFlights)
		if googleResult != nil {
			googleStatus.RetrievedAt = retrievedAtText(googleResult.PageRetrievedAt)
		}
	default:
		googleStatus.Status = models.ClassifyProviderError(googleErr)
		googleStatus.Error = googleErr.Error()
		googleStatus.Reason = models.ReasonOf(googleErr)
	}
	if googleSucceeded {
		googleStatus.FixHintCode, googleStatus.FixHint = pageFilterNote(opts, googleFlights)
	} else {
		// When Google can be asked again, and the exact page to open (MIK-11488).
		noteGoogleMiss(ctx, &googleStatus, client, googleErr, origin, destination, date, opts)
	}

	kiwiOut := outcomes[0]
	skiplaggedOut := outcomes[1]
	ryanairOut := outcomes[2]
	wizzairOut := outcomes[3]
	transaviaOut := outcomes[4]
	easyjetOut := outcomes[5]
	vuelingOut := outcomes[6]
	norwegianOut := outcomes[7]

	statuses := []models.ProviderStatus{
		googleStatus,
		kiwiOut.status,
		skiplaggedOut.status,
		ryanairOut.status,
		wizzairOut.status,
		transaviaOut.status,
		easyjetOut.status,
		vuelingOut.status,
		norwegianOut.status,
	}

	kiwiFlights := kiwiOut.flights
	kiwiErr := kiwiOut.err
	kiwiSucceeded := kiwiOut.succeeded
	skiplaggedFlights := skiplaggedOut.flights
	skiplaggedErr := skiplaggedOut.err
	skiplaggedSucceeded := skiplaggedOut.succeeded
	ryanairFlights := ryanairOut.flights
	ryanairErr := ryanairOut.err
	ryanairSucceeded := ryanairOut.succeeded
	wizzairFlights := wizzairOut.flights
	wizzairErr := wizzairOut.err
	wizzairSucceeded := wizzairOut.succeeded
	transaviaFlights := transaviaOut.flights
	transaviaErr := transaviaOut.err
	transaviaSucceeded := transaviaOut.succeeded
	easyjetFlights := easyjetOut.flights
	easyjetErr := easyjetOut.err
	easyjetSucceeded := easyjetOut.succeeded
	vuelingFlights := vuelingOut.flights
	vuelingErr := vuelingOut.err
	vuelingSucceeded := vuelingOut.succeeded
	norwegianFlights := norwegianOut.flights
	norwegianErr := norwegianOut.err
	norwegianSucceeded := norwegianOut.succeeded

	// Every provider's fares enter the result through one conversion into the
	// ranking currency (the caller's, else the user's display currency; see
	// RankingCurrency), so the merge, the budget and the sort compare like
	// with like. A fare that cannot be converted is kept apart in UnrankedFares,
	// never ranked.
	googleFlights = googleRowsWithCurrency(googleFlights, opts.Currency)
	intake := newFareIntake(ctx, RankingCurrency(opts))
	googleFlights = intake.take(googleFlights)
	kiwiFlights = intake.take(kiwiFlights)
	skiplaggedFlights = intake.take(skiplaggedFlights)
	ryanairFlights = intake.take(ryanairFlights)
	wizzairFlights = intake.take(wizzairFlights)
	transaviaFlights = intake.take(transaviaFlights)
	easyjetFlights = intake.take(easyjetFlights)
	vuelingFlights = intake.take(vuelingFlights)
	norwegianFlights = intake.take(norwegianFlights)
	rankedPool := slices.Concat(googleFlights, kiwiFlights, skiplaggedFlights, ryanairFlights, wizzairFlights,
		transaviaFlights, easyjetFlights, vuelingFlights, norwegianFlights)

	mergedFlights, feeUnranked := mergeRankedFlights(ctx, googleFlights, kiwiFlights, skiplaggedFlights, opts, ryanairFlights, wizzairFlights, transaviaFlights, easyjetFlights, vuelingFlights, norwegianFlights)
	intake.unranked = append(intake.unranked, feeUnranked...)

	// Cross-shop re-pricing (MIK-4956 Phase C): re-price each segment of a
	// Kiwi-discovered self-connect itinerary on Google Flights and append a
	// "book-direct" separate-tickets alternative. Gated + append-only, so it
	// never alters the existing merge/booking flow. A segment that cannot be
	// priced yields a non-definitive status -> completeness goes partial below
	// (no fabricated total). Only runs when Google succeeded (it is the pricer).
	// While crossShopCanRun is false (one Google page per search), switching it
	// on says up front that it did not run instead of failing every segment.
	if crossShopEnabled() && !crossShopCanRun {
		statuses = append(statuses, models.ProviderStatus{
			ID: crossShopProviderID, Name: crossShopProviderName,
			Status: models.StatusSkipped, Error: crossShopNotRunNote,
		})
	} else if crossShopEnabled() && googleSucceeded {
		alts, xshopStatus := enrichCrossShop(ctx, mergedFlights, googleSegmentPricer(intake.cur), crossShopDefaultWindow, opts)
		statuses = append(statuses, xshopStatus)
		if len(alts) > 0 {
			mergedFlights = appendBookDirect(mergedFlights, alts, intake, opts)
		}
	}

	// One plausibility pass after every merge and append, so book-direct
	// alternatives are held to the same checks as provider fares.
	mergedFlights, implausible := dropImplausible(mergedFlights, origin, destination, opts.ReturnDate)
	// The fares shown apart are held to the same plausibility rules.
	intake.unranked, _ = dropImplausible(intake.unranked, origin, destination, opts.ReturnDate)

	if googleSucceeded || kiwiSucceeded || skiplaggedSucceeded || ryanairSucceeded || wizzairSucceeded || transaviaSucceeded || easyjetSucceeded || vuelingSucceeded || norwegianSucceeded {
		var googleAt time.Time // set when Google's fares came from the store
		if googleResult != nil {
			googleAt = googleResult.PageRetrievedAt
		}
		annotateFlightConfidence(mergedFlights, time.Now(), googleAt)
		result := &models.FlightSearchResult{
			Success:          true,
			Count:            len(mergedFlights),
			TripType:         tripTypeForSearch(opts),
			Flights:          mergedFlights,
			ProviderStatuses: statuses,
			Completeness:     models.ComputeCompleteness(statuses),
		}
		result.ImplausibleDropped = implausible
		result.UnrankedFares, result.UnrankedOmitted = intake.shownApart(opts)
		result.BudgetNote = budgetNote(opts, intake.cur, plausibleDistinct(rankedPool, origin, destination, opts.ReturnDate), len(mergedFlights))
		result.CurrencyNote = intake.currencyNote()
		// Auto-compose the savings engine: surface the single best cheaper
		// synthesized option (hidden-city, positioning, split, …) alongside the
		// naive flights, unless opted out or this is a nested detector search.
		attachFlightHackSaving(ctx, result, origin, destination, date, opts)
		return result, nil
	}

	errs := []error{}
	if googleErr != nil && !warm { // a page not sent is not a Google failure
		errs = append(errs, googleErr)
	}
	if kiwiErr != nil {
		errs = append(errs, kiwiErr)
	}
	if skiplaggedErr != nil {
		errs = append(errs, skiplaggedErr)
	}
	if ryanairErr != nil {
		errs = append(errs, ryanairErr)
	}
	if wizzairErr != nil {
		errs = append(errs, wizzairErr)
	}
	if transaviaErr != nil {
		errs = append(errs, transaviaErr)
	}
	if easyjetErr != nil {
		errs = append(errs, easyjetErr)
	}
	if vuelingErr != nil {
		errs = append(errs, vuelingErr)
	}
	if norwegianErr != nil {
		errs = append(errs, norwegianErr)
	}
	if len(errs) > 0 {
		err := errors.Join(errs...)
		return &models.FlightSearchResult{
			Error:            err.Error(),
			ProviderStatuses: statuses,
		}, err
	}

	// No source answered and none failed: every source was skipped for this
	// search (for example a round trip's leg, where Google is not asked and
	// the others cannot serve the options). Said as such, not as a fault.
	// A list-page pair Google listed no fare for says that, not "no source".
	if isListSkip(googleErr) {
		return &models.FlightSearchResult{Error: googleErr.Error(), ProviderStatuses: statuses}, googleErr
	}
	return &models.FlightSearchResult{
		Error:            errNoSourceAsked.Error(),
		ProviderStatuses: statuses,
	}, errNoSourceAsked
}

// errNoSourceAsked is a search in which every source was skipped: nothing
// failed. A round trip still counts it as a leg error when no row is left
// (a known limit, kept because a failed native provider then still reads
// as a failed search).
var errNoSourceAsked = errors.New("no flight source was asked: every source was skipped for this search")

// annotateFlightConfidence attaches an honest bookability Confidence to every
// flight (innovation #3). Prices are scored from the freshness of the just-
// fetched quote, provider reliability, and multi-source corroboration via the
// shared fareintel scorer. Synthetic separate-ticket itineraries are flagged as
// higher risk. Results with no usable signal are left unrated, never faked.
// googleAt, when set, is the age Google's stored fares are scored with.
func annotateFlightConfidence(flights []models.FlightResult, now, googleAt time.Time) {
	labelUnpricedFlights(flights)
	for i := range flights {
		f := &flights[i]
		provider := f.Provider
		if provider == "" {
			provider = f.CheapestSource
		}
		retrievedAt := now
		if provider == "google_flights" && !googleAt.IsZero() {
			retrievedAt = googleAt
		}
		c := fareintel.ScoreConfidence(fareintel.ConfidenceInput{
			Price:           f.PriceForRanking(),
			Currency:        f.Currency,
			Provider:        provider,
			RetrievedAt:     retrievedAt,
			Now:             now,
			Sources:         f.Sources,
			SeparateTickets: f.BookDirect || f.SelfConnect,
		})
		f.Confidence = &c
	}
}

// labelUnpricedFlights marks results without a fare as price-unavailable and
// clears the label from results a merge has since priced, so merged results
// from any provider never present price 0 as a fare or a fare as unknown.
func labelUnpricedFlights(flights []models.FlightResult) {
	for i := range flights {
		switch f := &flights[i]; {
		case f.Price <= 0:
			f.PriceProvenance = models.PriceUnavailable
		case f.PriceProvenance == models.PriceUnavailable:
			f.PriceProvenance = ""
		}
	}
}

func cloneFlightSearchResult(shared *models.FlightSearchResult) *models.FlightSearchResult {
	if shared == nil {
		return nil
	}

	// singleflight.Do shares the winning *FlightSearchResult pointer across all
	// concurrent callers for the same key. MCP handlers post-filter Flights and
	// rewrite Count, so each caller needs its own result header and independent
	// nested slices/pointers to avoid racing on shared state.
	cp := *shared
	if shared.Flights != nil {
		cp.Flights = make([]models.FlightResult, len(shared.Flights))
		for i, flight := range shared.Flights {
			cp.Flights[i] = flight.Clone()
		}
	}
	cp.ProviderStatuses = slices.Clone(shared.ProviderStatuses)
	if shared.UnrankedFares != nil {
		cp.UnrankedFares = make([]models.FlightResult, len(shared.UnrankedFares))
		for i, f := range shared.UnrankedFares {
			cp.UnrankedFares[i] = f.Clone()
		}
	}
	cp.Completeness = shared.Completeness.Clone()
	cp.ImplausibleDropped = maps.Clone(shared.ImplausibleDropped)
	cp.HackSaving = shared.HackSaving.Clone()
	cp.Destination = shared.Destination.Clone()
	return &cp
}

func sharedFlightResult(v any, err error) (*models.FlightSearchResult, error) {
	if err != nil {
		if r, ok := v.(*models.FlightSearchResult); ok {
			return cloneFlightSearchResult(r), err
		}
		return &models.FlightSearchResult{Error: err.Error()}, err
	}
	return cloneFlightSearchResult(v.(*models.FlightSearchResult)), nil
}

// isFlightPayload reports whether a decoded Google Flights `inner` payload is a
// genuine flight response. Real responses are JSON arrays (parseFlights walks
// indices [2]/[3]); error/challenge payloads (ErrorResponse objects, "sorry"
// interstitials) decode to objects or scalars. This is the reliable, conservative
// signal that separates an upstream error from malformed-but-real flight data.
func isFlightPayload(inner any) bool {
	_, ok := inner.([]any)
	return ok
}

// googleUpstreamStatusError maps an HTTP status to a typed, retryable rate-limit
// error when Google signals it is rate-limiting, blocking, or overloaded
// (429/403/503). It returns nil for every other status so the normal parse path
// (including the generic non-200 branch) is untouched. The message is clean and
// never contains the legacy "unexpected flight data format" string.
func googleUpstreamStatusError(status int) error {
	switch status {
	case 429:
		return fmt.Errorf("google flights rate-limited (HTTP 429): %w", models.ErrRateLimited)
	case 403:
		return googleBlockedError{msg: "google flights blocked the request (HTTP 403)"}
	case 503:
		return fmt.Errorf("google flights temporarily unavailable (HTTP 503): %w", models.ErrRateLimited)
	}
	return nil
}
