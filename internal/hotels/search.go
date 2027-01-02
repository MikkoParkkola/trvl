package hotels

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"sync"
	"time"

	"github.com/MikkoParkkola/trvl/internal/batchexec"
	"github.com/MikkoParkkola/trvl/internal/breaker"
	"github.com/MikkoParkkola/trvl/internal/logredact"
	"github.com/MikkoParkkola/trvl/internal/models"
	"github.com/MikkoParkkola/trvl/internal/providers"
	"golang.org/x/sync/singleflight"
)

var (
	defaultClient     *batchexec.Client
	defaultClientOnce sync.Once
)

// HotelRateManager is the shared rate manager for hotel providers.
var HotelRateManager = NewRateManager()

// hotelBreaker is the shared circuit breaker for the hand-rolled scraper
// fan-out. A scraper that fails DefaultThreshold times in a row (dead cookie,
// blocked endpoint, hard 429) is skipped for DefaultCooldown instead of being
// hammered on every search, then retried via a half-open probe.
var hotelBreaker = breaker.New()

// SearchBooking searches hotels on Booking.com. Overridable in tests.
var SearchBooking = defaultSearchBooking

// fetchHotelPageFullFn is the seam for fetching one Google Hotels page. Tests
// override it to exercise the degrade-gracefully path when Google is blocked.
var fetchHotelPageFullFn = fetchHotelPageFull

// hotelGroup deduplicates concurrent in-flight searches with identical parameters.
var hotelGroup singleflight.Group

const (
	sharedHotelSearchTimeout = 60 * time.Second
)

// hotelAuxProviderTimeout is how long a search waits for the sources besides
// Google. One slow source is enough to use all of it, so it stays well under
// the 10 seconds a first answer may take (MIK-11819). A variable for tests.
var hotelAuxProviderTimeout = 8 * time.Second

// googleHotelsPatience is how long after a search began Google Hotels is still
// waited for once another source has hotels. Longer than the others get: a
// lookup of one hotel or a filtered list may need Google's rows, and a normal
// search with Google took up to 11.3 s in all. A variable for tests.
var googleHotelsPatience = 12 * time.Second

// errGoogleHotelsLate is Google Hotels cut after googleHotelsPatience.
var errGoogleHotelsLate = fmt.Errorf("google hotels ran out of time: %w", context.DeadlineExceeded)

// externalProviderRuntime is set by the MCP server when providers are configured.
// It is nil when no external providers are available.
var (
	externalProviderRuntime   *providers.Runtime
	externalProviderRuntimeMu sync.RWMutex
)

// SetExternalProviderRuntime configures the external provider runtime for hotel searches.
func SetExternalProviderRuntime(rt *providers.Runtime) {
	externalProviderRuntimeMu.Lock()
	externalProviderRuntime = rt
	externalProviderRuntimeMu.Unlock()
}

// getExternalProviderRuntime returns the current external provider runtime.
func getExternalProviderRuntime() *providers.Runtime {
	externalProviderRuntimeMu.RLock()
	defer externalProviderRuntimeMu.RUnlock()
	return externalProviderRuntime
}

// DefaultClient returns a shared batchexec.Client for the hotels package.
// The client is created once and reused across all requests, enabling
// connection reuse and shared rate limiting.
func DefaultClient() *batchexec.Client {
	defaultClientOnce.Do(func() {
		defaultClient = batchexec.NewClient()
		// Hotel searches make several sequential page requests.
		// Google Travel rate-limits at ~2 req/s; the default
		// 10 req/s triggers persistent 429 blocks.
		defaultClient.SetRateLimit(2)
	})
	return defaultClient
}

// HotelSearchOptions configures a hotel search.
type HotelSearchOptions struct {
	CheckIn      string // YYYY-MM-DD
	CheckOut     string // YYYY-MM-DD
	Guests       int    // the whole party, children included; 0 means 2 adults plus the children
	ChildrenAges []int  // one age per child; the adults are Guests minus these (see models.PartyOf)
	Rooms        int
	Stars        int    // 0 = any, 2-5 filter
	Sort         string // "cheapest", "rating", "distance", "stars"
	Currency     string // default "USD"

	// Post-fetch filters.
	MinPrice      float64 // minimum price per night (0 = no filter)
	MaxPrice      float64 // maximum price per night (0 = no filter)
	MinRating     float64 // minimum guest rating on 0-10 scale, e.g. 8.0 (0 = no filter)
	MaxDistanceKm float64 // max km from city center (0 = no filter)
	// StayTerm picks which prices the search returns: StayNightly (the
	// default), StayIncludeMonthly (long-stay accommodation search) or StayAuto
	// (hotel lists: monthly rentals too for a stay of a month or more).
	StayTerm  StayTerm
	Amenities []string // required amenities, all must match (nil = no filter)
	CenterLat float64  // city center latitude (resolved automatically if 0)
	CenterLon float64  // city center longitude (resolved automatically if 0)

	// Enrichment options.
	EnrichAmenities bool // fetch detail pages for top hotels to get full amenity lists
	EnrichLimit     int  // max hotels to enrich (default: 5, max: 10)

	// EnrichRooms looks up real room prices for the top ranked hotels that
	// have a source to ask; see canAskForRooms.
	EnrichRooms bool
	// googleRefused says Google turned this search away, or is cooling down after
	// turning another one away, so no later step asks it.
	googleRefused bool

	// MaxPages overrides the default pagination depth (maxPages).
	// Compound commands (trip-cost, weekend, multi-city) set this to 1
	// because they only need the cheapest result, not 75 hotels.
	// 0 means use the default (maxPages).
	MaxPages int

	// FreeCancellation filters for hotels offering free cancellation when true.
	FreeCancellation bool

	// RefundableRequired filters for refundable rates when provider support
	// exists. Providers that cannot pre-filter still expose refundability in
	// room-level offers so callers can reject non-matching rates.
	RefundableRequired bool

	// PropertyType restricts results to a specific property category.
	// Accepted values: "hotel", "apartment", "hostel", "resort", "bnb", "villa".
	// Empty string means no filter.
	PropertyType string

	// Brand filters results to hotels whose name contains the brand string
	// (case-insensitive). Applied as a client-side post-filter since Google
	// Hotels does not expose a server-side brand/chain parameter.
	// Examples: "hilton", "marriott", "ibis", "hyatt".
	Brand string

	// EcoCertified filters for hotels with sustainability certifications
	// (Google's "Eco-certified" badge). Applied server-side via the &ecof=1
	// URL parameter. When true, all returned hotels are marked EcoCertified.
	EcoCertified bool

	// Extended provider-specific filters passed through to external providers.
	MinBedrooms    int    // minimum bedrooms (Airbnb)
	MinBathrooms   int    // minimum bathrooms (Airbnb)
	MinBeds        int    // minimum beds (Airbnb)
	RoomType       string // "entire_home", "private_room", "shared_room", "hotel_room" (Airbnb)
	Superhost      bool   // Superhost-only (Airbnb)
	InstantBook    bool   // instant-bookable only (Airbnb)
	MaxDistanceM   int    // max distance from center in meters (Booking nflt=distance)
	Sustainable    bool   // eco/sustainable properties (Booking nflt=sustainable)
	MealPlan       bool   // breakfast/meal included (Booking nflt=mealplan)
	IncludeSoldOut bool   // include sold-out properties (Booking nflt=oos)

	// Need-level amenities that should survive into provider/detail searches.
	MustHaveKitchen   bool
	MustHaveWifi      bool
	MustHaveWorkspace bool

	// Stealth opts into the operator-authorized stealth transport for the
	// Google Hotels fetch. It is DEFAULT OFF (zero value). Even when true,
	// stealth activates ONLY for a request whose host is on the operator
	// allowlist (TRVL_STEALTH_ALLOWLIST); a requested-but-unauthorized host
	// runs the normal path and logs a single refusal line. See internal/stealth.
	Stealth bool
	// Scope: does the location name a place or a property? See HotelSearchScope.
	Scope HotelSearchScope

	// Unverified: what the stars and property-type filters do with results that
	// carry no star rating or no inferred property type (default: keep them).
	Unverified UnverifiedPolicy
	// PropertyTypeFilter is a property type the caller asked for: the merged
	// results are filtered on it. PropertyType alone (also set from a profile
	// hint) only steers the sources.
	PropertyTypeFilter string

	// Providers restricts the search to these source ids (see ParseHotelProviders);
	// empty runs every source. ProviderTimeout is each source's time budget;
	// zero uses TRVL_PROVIDER_TIMEOUT, else the default.
	Providers       []string
	ProviderTimeout time.Duration
}

// SearchHotels searches for hotels in the given location.
//
// The location can be a city name, address, or any text that Google Travel
// accepts as a destination query. We fetch the Google Travel Hotels page
// directly and parse the embedded JSON data from AF_initDataCallback blocks.
func SearchHotels(ctx context.Context, location string, opts HotelSearchOptions) (*models.HotelSearchResult, error) {
	return SearchHotelsWithClient(ctx, DefaultClient(), location, opts)
}

// SearchHotelsWithClient is like SearchHotels but reuses the provided client.
func SearchHotelsWithClient(ctx context.Context, client *batchexec.Client, location string, opts HotelSearchOptions) (*models.HotelSearchResult, error) {
	res, _, err := searchHotelsCall(ctx, client, location, opts)
	return res, err
}

// searchHotelsCore performs the actual hotel search without singleflight wrapping.
// call records every Google request, in order, for the run's caller (#826).
func searchHotelsCore(ctx context.Context, client *batchexec.Client, location string, opts HotelSearchOptions, call *googleCall) (*models.HotelSearchResult, error) {
	started := time.Now()
	googleLocation := normalizeHotelCity(location)
	pageLimit := hotelPageLimit(opts.MaxPages)

	// A --provider list that leaves Google Hotels out skips its fetch.
	wantGoogle := providerWanted(opts.Providers, "google_hotels")
	if !wantGoogle {
		pageLimit = 0
	}

	// Check rate limit status and warn the user.
	// When throttled, requests may fail until the cooldown period elapses.
	// Use 'trvl rate-status' to check current provider status.
	if HotelRateManager.IsThrottled("google") {
		slog.Warn("Google Hotels is throttled — requests may fail until cooldown elapses (60s). Use 'trvl rate-status'.")
	}
	if HotelRateManager.IsThrottled("booking") {
		slog.Warn("Booking.com is throttled — requests may fail until cooldown elapses (60s). Use 'trvl rate-status'.")
	}

	var totalAvailable int
	// googlePrimaryErr holds a failure of Google's primary-sort fetch. It is not
	// fatal on its own: auxiliary providers run in parallel and may still return
	// hotels. It is surfaced only if every provider comes back empty.
	var googlePrimaryErr error
	// Accumulate raw results per-page; MergeHotelResults deduplicates at the end.
	var rawBatches [][]models.HotelResult
	var providerStatuses []models.ProviderStatus
	var providerStatusesMu sync.Mutex
	addProviderStatus := func(status models.ProviderStatus) {
		providerStatusesMu.Lock()
		providerStatuses = append(providerStatuses, status)
		providerStatusesMu.Unlock()
	}
	addProviderStatuses := func(statuses []models.ProviderStatus) {
		if len(statuses) == 0 {
			return
		}
		providerStatusesMu.Lock()
		providerStatuses = append(providerStatuses, statuses...)
		providerStatusesMu.Unlock()
	}

	// Run parallel searches against Trivago, optional Booking.com, and
	// user-configured external providers. All auxiliary providers are non-fatal:
	// failures log a warning and contribute zero results.
	auxOpts := opts
	auxTasks := make([]hotelAuxTask, 0, 14)

	// addAux registers one auxiliary scraper under the shared circuit breaker.
	// A provider whose breaker is tripped is skipped (and surfaces an honest
	// circuit_broken status) rather than retried; otherwise its result/error is
	// recorded so the breaker trips after repeated failures and recovers on a
	// successful probe. Zero results without an error counts as success.
	addAux := func(id, name, source string, search func(context.Context, string, HotelSearchOptions) ([]models.HotelResult, error)) {
		auxTasks = append(auxTasks, hotelAuxTask{
			id:        id,
			name:      name,
			breakerID: id,
			run: func(providerCtx context.Context) hotelAuxOutcome {
				if hotelBreaker.Tripped(id) {
					return hotelAuxOutcome{statuses: []models.ProviderStatus{{
						ID:      id,
						Name:    name,
						Status:  models.StatusCircuitBroken,
						Error:   "skipped: recent failures tripped the circuit breaker",
						FixHint: "wait for the cooldown to elapse, then it retries automatically",
					}}}
				}
				res, err := search(providerCtx, location, auxOpts)
				if ctxErr := providerCtx.Err(); ctxErr != nil {
					slog.Warn(id+" search failed", "error", logredact.Err(ctxErr))
					return hotelAuxOutcome{
						statuses:      []models.ProviderStatus{hotelProviderStatusFromError(id, name, ctxErr)},
						breakerAction: hotelAuxBreakerFailure,
					}
				}
				if errors.Is(err, models.ErrNotApplicable) {
					// Not served here: no strike, no reset; nothing was learnt
					// about the provider's health.
					return hotelAuxOutcome{statuses: []models.ProviderStatus{hotelProviderStatusFromError(id, name, err)}}
				}
				if err != nil {
					slog.Warn(id+" search failed", "error", logredact.Err(err))
					return hotelAuxOutcome{
						statuses:      []models.ProviderStatus{hotelProviderStatusFromError(id, name, err)},
						breakerAction: hotelAuxBreakerFailure,
					}
				}
				if source != "" {
					res = tagHotelSource(res, source)
				}
				return hotelAuxOutcome{
					results:       res,
					statuses:      []models.ProviderStatus{hotelProviderStatusFromResults(id, name, len(res))},
					breakerAction: hotelAuxBreakerSuccess,
				}
			},
		})
	}

	// The keyless auxiliary sources, one inventory shared with ParseHotelProviders
	// (see hotelAuxSources). Non-fatal: failures log a warning and contribute
	// zero results.
	for _, src := range hotelAuxSources() {
		addAux(src.id, src.name, src.source, src.search)
	}
	if slices.Contains(opts.Providers, hotelAnyplaceID) {
		auxTasks = append(auxTasks, anyplaceTask())
	}

	// Expedia OTA (opt-in, endpoint-gated). Expedia's hotel search surface is
	// Akamai Bot Manager-defended (HTTP 429 + captcha challenge for plain
	// clients), so it is never queried by default — the operator opts in by
	// pointing EXPEDIA_API_BASE at a reachable JSON availability endpoint. When
	// unconfigured we surface an honest not_configured status (with the
	// AKAMAI_BLOCK root cause and a fix hint) rather than a silent skip or a
	// fabricated empty result. Non-fatal in all cases.
	auxTasks = append(auxTasks, hotelAuxTask{id: "expedia", name: "Expedia", breakerID: "expedia", run: func(providerCtx context.Context) hotelAuxOutcome {
		if !expediaConfigured() {
			return hotelAuxOutcome{statuses: []models.ProviderStatus{{
				ID:          "expedia",
				Name:        "Expedia",
				Status:      models.StatusNotConfigured,
				Error:       "Expedia's public hotel search is Akamai Bot Manager-defended (HTTP 429 + captcha challenge); it is opt-in and requires a reachable endpoint",
				FixHint:     "set EXPEDIA_API_BASE to an authorised partner/Rapid API endpoint or a self-hosted proxy that returns the JSON availability API",
				FixHintCode: "AKAMAI_BLOCK",
			}}}
		}
		if hotelBreaker.Tripped("expedia") {
			return hotelAuxOutcome{statuses: []models.ProviderStatus{{
				ID:      "expedia",
				Name:    "Expedia",
				Status:  models.StatusCircuitBroken,
				Error:   "skipped: recent failures tripped the circuit breaker",
				FixHint: "wait for the cooldown to elapse, then it retries automatically",
			}}}
		}
		res, err := SearchExpedia(providerCtx, location, auxOpts)
		if ctxErr := providerCtx.Err(); ctxErr != nil {
			slog.Warn("expedia search failed", "error", logredact.Err(ctxErr))
			return hotelAuxOutcome{
				statuses:      []models.ProviderStatus{hotelProviderStatusFromError("expedia", "Expedia", ctxErr)},
				breakerAction: hotelAuxBreakerFailure,
			}
		}
		if err != nil {
			slog.Warn("expedia search failed", "error", logredact.Err(err))
			return hotelAuxOutcome{
				statuses:      []models.ProviderStatus{hotelProviderStatusFromError("expedia", "Expedia", err)},
				breakerAction: hotelAuxBreakerFailure,
			}
		}
		return hotelAuxOutcome{
			results:       tagHotelSource(res, "expedia"),
			statuses:      []models.ProviderStatus{hotelProviderStatusFromResults("expedia", "Expedia", len(res))},
			breakerAction: hotelAuxBreakerSuccess,
		}
	}})

	// External providers (user-configured via configure_provider MCP tool).
	// This includes any provider the user has set up: Booking.com, Airbnb,
	// Hostelworld, VRBO, etc. — all configured through the provider system.
	if eprt := getExternalProviderRuntime(); eprt != nil {
		auxTasks = append(auxTasks, hotelAuxTask{id: "external", name: "Configured hotel providers", run: func(providerCtx context.Context) hotelAuxOutcome {
			lat, lon, err := ResolveLocation(providerCtx, location)
			if err != nil {
				slog.Warn("external providers: geocode failed", "error", logredact.Err(err))
				return hotelAuxOutcome{statuses: []models.ProviderStatus{hotelProviderStatusFromError("external", "Configured hotel providers", err)}}
			}
			filters := &providers.HotelFilterParams{
				MinPrice:          opts.MinPrice,
				MaxPrice:          opts.MaxPrice,
				PropertyType:      opts.PropertyType,
				Sort:              opts.Sort,
				Stars:             opts.Stars,
				MinRating:         opts.MinRating,
				Amenities:         opts.Amenities,
				FreeCancellation:  opts.FreeCancellation,
				Refundable:        opts.RefundableRequired,
				ChildrenAges:      opts.ChildrenAges,
				Rooms:             opts.Rooms,
				MinBedrooms:       opts.MinBedrooms,
				MinBathrooms:      opts.MinBathrooms,
				MinBeds:           opts.MinBeds,
				RoomType:          opts.RoomType,
				Superhost:         opts.Superhost,
				InstantBook:       opts.InstantBook,
				MaxDistanceM:      opts.MaxDistanceM,
				Sustainable:       opts.Sustainable,
				MealPlan:          opts.MealPlan,
				IncludeSoldOut:    opts.IncludeSoldOut,
				MustHaveKitchen:   opts.MustHaveKitchen,
				MustHaveWifi:      opts.MustHaveWifi,
				MustHaveWorkspace: opts.MustHaveWorkspace,
				Bounds:            resolvedBounds(location),
				MaxPages:          opts.MaxPages,
			}
			res, statuses, err := eprt.SearchHotels(providerCtx, location, lat, lon,
				auxOpts.CheckIn, auxOpts.CheckOut, auxOpts.Currency, auxOpts.Guests, filters)
			if providerCtx.Err() != nil {
				return hotelAuxOutcome{statuses: []models.ProviderStatus{hotelProviderStatusFromError("external", "Configured hotel providers", providerCtx.Err())}}
			}
			if err != nil {
				slog.Warn("external providers search failed", "error", logredact.Err(err))
				if len(statuses) == 0 {
					statuses = []models.ProviderStatus{hotelProviderStatusFromError("external", "Configured hotel providers", err)}
				}
				return hotelAuxOutcome{statuses: statuses}
			}
			return hotelAuxOutcome{results: res, statuses: statuses}
		}})
	}

	auxTasks = scopedAuxTasks(auxTasks, opts.Scope)
	auxTasks = providerAuxTasks(auxTasks, opts.Providers)
	// Google Hotels gets the per-provider deadline too, when the caller or
	// TRVL_PROVIDER_TIMEOUT set one. Without one it has the whole search's time
	// while it is the only hope; once another source has hotels it has
	// googleHotelsPatience, so a hanging Google cannot cost the user what the
	// others found (MIK-11819).
	budget := effectiveHotelProviderTimeout(opts)
	_, explicit := explicitHotelProviderTimeout(opts)
	gctx, cutGoogle := context.WithCancelCause(ctx)
	defer cutGoogle(nil)
	if explicit {
		var gcancel context.CancelFunc
		gctx, gcancel = context.WithTimeout(gctx, budget)
		defer gcancel()
	}

	// Google's pages come one after another; the other sources are asked
	// meanwhile.
	auxDone := make(chan []hotelAuxOutcome, 1)
	lateAt := started.Add(googleHotelsPatience)
	go func() {
		got := collectHotelAuxTasks(ctx, budget, auxTasks)
		// Only hotels that pass the filters make Google dispensable. Looked at
		// before the results are handed over, on a copy: the filter reuses its input.
		found := slices.ContainsFunc(got, func(o hotelAuxOutcome) bool {
			return len(filterHotels(slices.Clone(o.results), opts)) > 0
		})
		auxDone <- got
		if explicit || !found {
			return
		}
		select {
		case <-time.After(time.Until(lateAt)):
			cutGoogle(errGoogleHotelsLate)
		case <-gctx.Done(): // the search is over
		}
	}()

	var googleLate error // a page after the first that ran out of time
	for page := 0; page < pageLimit; page++ {
		var got parseResult
		err := context.Cause(gctx) // out of time between two pages
		if err == nil {
			got, err = fetchHotelPageFullFn(gctx, client, googleLocation, opts, page*pageSize)
			if errors.Is(err, context.Canceled) && !errors.Is(err, models.ErrRateLimited) && context.Cause(gctx) == errGoogleHotelsLate {
				err = errGoogleHotelsLate
			}
		}
		call.note(0, err)
		if err != nil {
			// Keep what the earlier pages and the other sources returned. A
			// failed first page surfaces only if every source comes back empty
			// (see the post-merge check below).
			late := errors.Is(err, context.DeadlineExceeded)
			if page == 0 {
				googlePrimaryErr = err
				if !late { // running out of time is not a refusal
					HotelRateManager.Record429("google")
				}
			} else if late {
				googleLate = err
			}
			break
		}
		if page == 0 {
			HotelRateManager.RecordRequest("google")
			totalAvailable = got.TotalAvailable
		} else if len(got.Hotels) == 0 {
			break // end of results
		}
		rawBatches = append(rawBatches, tagHotelSource(got.Hotels, "google_hotels"))
	}
	googleRows := countHotelBatchResults(rawBatches)
	switch {
	case !wantGoogle:
		// Not requested: no Google status either.
	case googlePrimaryErr != nil && googleRows == 0:
		// Google's primary-sort fetch was blocked/failed and returned nothing
		// (a primary failure breaks the sort loop before any batch is kept, so
		// rawBatches is empty here). Classify the error — rate-limited bot-wall
		// vs hard failure — so the completeness model marks Google as MISSING
		// coverage rather than a definitive no-hit. Otherwise a bot-walled
		// primary provider would let renderers claim exhaustive coverage the
		// search never actually had. Mirrors the per-provider error handling the
		// auxiliary providers below already use.
		addProviderStatus(hotelProviderStatusFromError("google_hotels", "Google Hotels", googlePrimaryErr))
	case call.refusal() != nil:
		// Google answered, then refused a later page or sort: a partial
		// answer, never a complete one (#834).
		st := hotelProviderStatusFromError("google_hotels", "Google Hotels", call.refusal())
		st.Results = googleRows
		addProviderStatus(st)
	case googleLate != nil:
		// The first pages came, a later one ran out of time: also partial.
		st := hotelProviderStatusFromError("google_hotels", "Google Hotels", googleLate)
		st.Results = googleRows
		addProviderStatus(st)
	default:
		addProviderStatus(hotelProviderStatusFromResults("google_hotels", "Google Hotels", googleRows))
	}

	auxOutcomes := <-auxDone
	var externalResults []models.HotelResult
	// A timeout cut short by the caller's own budget says nothing about the
	// source's health, so it must not feed the shared breaker.
	shortBudget := effectiveHotelProviderTimeout(opts) < hotelAuxProviderTimeout
	for index, outcome := range auxOutcomes {
		if !shortBudget || !hotelTimedOut(outcome) {
			applyHotelAuxBreakerOutcome(auxTasks[index], outcome)
		}
		if len(outcome.results) > 0 {
			rawBatches = append(rawBatches, outcome.results)
			if auxTasks[index].id == "external" {
				externalResults = outcome.results
			}
		}
		addProviderStatuses(outcome.statuses)
	}

	// Deduplicate across all pages, Trivago, and external
	// providers using name-normalisation + geo-proximity. MergeHotelResults
	// preserves all provider price sources and keeps the lowest price as the
	// primary.
	allBatches := rawBatches
	if len(externalResults) > 0 {
		slog.Info("external providers contributed results", "count", len(externalResults))
	}

	// Normalize currencies for truthful cross-currency ranking BEFORE merge (so
	// the merge headline compares within one currency) and before Min/Max filters.
	normalizeBatchesToTarget(ctx, allBatches, opts.Currency)

	hotels := models.MergeHotelResults(allBatches...)

	// If Google's primary fetch failed AND no other provider returned anything,
	// surface the Google error — there is genuinely nothing to show. Otherwise
	// the search degrades gracefully to whatever providers did succeed.
	if len(hotels) == 0 && googlePrimaryErr != nil {
		return nil, googlePrimaryErr
	}

	// Monthly rents are not nightly prices: every search leaves them out before
	// the headline is picked, except the long-stay one (StayIncludeMonthly) and
	// a hotel list for a stay of a month or more (StayAuto, #802), so no caller
	// that multiplies by nights ever sees a monthly rent.
	hotels, monthlyOmitted := applyStayTerm(hotels, opts)
	// A data-error quote is dropped from each hotel before its headline and
	// savings are chosen; a hotel with no usable quote is dropped and counted.
	hotels, quotesOmitted := dropImplausibleQuotes(hotels)
	models.FinalizeHotelPriceTrust(hotels, opts.Currency, time.Now(), trustConverter(ctx))
	// FinalizeHotelPriceTrust may refresh Price/Currency from a source, so
	// re-assert ComparablePrice for any headline already in the target currency.
	ensureComparableInTargetCurrency(hotels, opts.Currency)
	annotateMonthlyRows(hotels, opts)
	// Rows without sources get their headline only now, and a monthly rent its
	// per-night figure: check those too.
	hotels, implausibleOmitted := dropImplausiblePrices(hotels)
	implausibleOmitted += quotesOmitted

	// Resolve city center coordinates. Used for distance filter/sort and
	// for computing DistanceKm on every hotel (useful info for the user
	// even when no distance filter is active).
	// A property search has no city to centre on.
	if opts.CenterLat == 0 && opts.CenterLon == 0 && opts.Scope != SearchScopeProperty {
		lat, lon, err := ResolveLocation(ctx, location)
		if err == nil {
			opts.CenterLat = lat
			opts.CenterLon = lon
		} else {
			slog.Warn("geocode failed, falling back to hotel median", "location", location, "error", logredact.Err(err))
			// Fallback: use the median of hotel coordinates as the center.
			// This gives a reasonable approximation when the external geocoder
			// is unavailable (rate-limited, network error, etc.).
			if lat, lon, ok := medianHotelCoords(hotels); ok {
				opts.CenterLat = lat
				opts.CenterLon = lon
			}
		}
	}

	// Log pre-filter counts by source for debugging merge visibility.
	if len(externalResults) > 0 {
		slog.Info("pre-filter hotel counts",
			"total", len(hotels),
			"google", countBySource(hotels, "google_hotels"),
			"trivago", countBySource(hotels, "trivago"),
			"external", countExternalSources(hotels),
		)
	}

	// Apply post-filters.
	hotels, farther := filterHotelsCounted(hotels, opts)
	// The cap is only applied when the centre is known (same test as the filter).
	appliedCapKm := 0.0
	if opts.CenterLat != 0 {
		appliedCapKm = opts.MaxDistanceKm
	}

	if len(externalResults) > 0 {
		slog.Info("post-filter hotel counts",
			"total", len(hotels),
			"external_surviving", countExternalSources(hotels),
		)
	}

	// Sort results.
	sortHotels(hotels, opts.Sort, opts.CenterLat, opts.CenterLon)

	// Compute distance from city center for every hotel with coordinates.
	// This is always useful context for the user, not just for filtering.
	if opts.CenterLat != 0 || opts.CenterLon != 0 {
		for i := range hotels {
			if hotels[i].Lat != 0 || hotels[i].Lon != 0 {
				hotels[i].DistanceKm = Haversine(opts.CenterLat, opts.CenterLon, hotels[i].Lat, hotels[i].Lon)
			}
		}
	}

	// Enrich top hotels with full amenity data from detail pages.
	if opts.EnrichAmenities && wantGoogle {
		hotels = enrichHotelAmenities(ctx, hotels, opts.EnrichLimit)
	}

	// Enrich top hotels with real room-level pricing via the unified
	// drill-down (Google/Booking/SerpAPI/Agoda). Runs before confidence
	// annotation so the verified room price is scored.
	// Room-level enrichment queries several sources (Google, Booking, SerpAPI,
	// Agoda), so a --provider selection skips it rather than reach sources the
	// caller left out.
	if opts.EnrichRooms && len(opts.Providers) == 0 {
		opts.googleRefused = call.refusal() != nil || HotelRateManager.IsThrottled("google")
		hotels = enrichHotelRooms(ctx, hotels, opts, started.Add(hotelRoomsDoneBy))
		// Enrichment adds quotes: check them before the headline is re-picked.
		var enrichQuotesDropped int
		hotels, enrichQuotesDropped = dropImplausibleQuotes(hotels)
		implausibleOmitted += enrichQuotesDropped
		// Enrichment appends verified room prices as new sources after the
		// initial finalize+sort, so re-run both: the verified room price wins
		// the headline (verified leads) and re-ranks ahead of cheaper teasers.
		models.FinalizeHotelPriceTrust(hotels, opts.Currency, time.Now(), trustConverter(ctx))
		// Enrichment may have adopted a verified price in the target currency;
		// re-assert ComparablePrice so ranking stays cross-currency honest.
		ensureComparableInTargetCurrency(hotels, opts.Currency)
		annotateMonthlyRows(hotels, opts)
		// Enrichment can adopt a new headline price: check it again.
		var enrichedDropped int
		hotels, enrichedDropped = dropImplausiblePrices(hotels)
		implausibleOmitted += enrichedDropped
		sortHotels(hotels, opts.Sort, opts.CenterLat, opts.CenterLon)
	}

	// When the eco-certified filter is active, all returned hotels have
	// Google's sustainability certification — mark them accordingly.
	if opts.EcoCertified {
		for i := range hotels {
			hotels[i].EcoCertified = true
		}
	}

	// Ensure every hotel has an openable booking URL without overwriting
	// provider-specific URLs that were already attached during source merges.
	for i := range hotels {
		if hotels[i].BookingURL == "" {
			hotels[i].BookingURL = buildHotelBookingURL(googleLocation, opts.CheckIn, opts.CheckOut)
		}
	}
	// Label every link, the Google fallback included, as offer, search or unknown.
	models.AnnotateHotelBookingURLKinds(hotels)

	// Mark adults-only properties so renderers and child-aware filters can act
	// on them. Detection is centralised here so every provider path benefits.
	for i := range hotels {
		if models.IsAdultsOnly(hotels[i].Name, hotels[i].Description) {
			hotels[i].AdultsOnly = true
		}
	}

	providerStatuses = coalesceProviderStatuses(providerStatuses)

	// Tier each hotel's rooms against the traveller's per-night cap. Runs over
	// every hotel whenever a cap is set (not just the enriched path), so rooms
	// are ordered within-budget first and the budget warnings are honest.
	if opts.MaxPrice > 0 {
		ptrs := make([]*models.HotelResult, len(hotels))
		for i := range hotels {
			ptrs[i] = &hotels[i]
		}
		ApplyRoomBudgetToHotels(ctx, ptrs, opts.MaxPrice, opts.Currency, agodaNights(opts.CheckIn, opts.CheckOut))
	}

	annotateHotelConfidence(hotels, time.Now())

	result := &models.HotelSearchResult{
		Success:            true,
		Count:              len(hotels),
		TotalAvailable:     totalAvailable,
		MaxDistanceKm:      appliedCapKm,
		FartherOmitted:     farther,
		MonthlyOmitted:     monthlyOmitted,
		ImplausibleOmitted: implausibleOmitted,
		Hotels:             hotels,
		ProviderStatuses:   providerStatuses,
		Completeness:       models.ComputeCompleteness(providerStatuses),
	}
	return result, nil
}

func cloneHotelSearchResult(shared *models.HotelSearchResult) *models.HotelSearchResult {
	if shared == nil {
		return nil
	}
	// singleflight.Do shares the winner's *HotelSearchResult pointer across all
	// callers. Trip planning and preference filters rewrite Count / Hotels and may
	// mutate nested hotel slices, so each caller needs an independent deep copy.
	cp := *shared
	if shared.Hotels != nil {
		cp.Hotels = make([]models.HotelResult, len(shared.Hotels))
		for i, hotel := range shared.Hotels {
			hotelCopy := hotel
			if hotel.Amenities != nil {
				hotelCopy.Amenities = append([]string(nil), hotel.Amenities...)
			}
			if hotel.RoomTypes != nil {
				hotelCopy.RoomTypes = make([]models.Room, len(hotel.RoomTypes))
				for j, room := range hotel.RoomTypes {
					roomCopy := room
					if room.Amenities != nil {
						roomCopy.Amenities = append([]string(nil), room.Amenities...)
					}
					hotelCopy.RoomTypes[j] = roomCopy
				}
			}
			if hotel.Sources != nil {
				hotelCopy.Sources = append([]models.PriceSource(nil), hotel.Sources...)
			}
			if hotel.PriceWarnings != nil {
				hotelCopy.PriceWarnings = append([]string(nil), hotel.PriceWarnings...)
			}
			cp.Hotels[i] = hotelCopy
		}
	}
	if shared.ProviderStatuses != nil {
		cp.ProviderStatuses = append([]models.ProviderStatus(nil), shared.ProviderStatuses...)
	}
	cp.Completeness = shared.Completeness.Clone()
	return &cp
}

func sharedHotelResult(v any, err error) (*models.HotelSearchResult, error) {
	if err != nil {
		if r, ok := v.(*models.HotelSearchResult); ok {
			return cloneHotelSearchResult(r), err
		}
		return nil, err
	}
	return cloneHotelSearchResult(v.(*models.HotelSearchResult)), nil
}
