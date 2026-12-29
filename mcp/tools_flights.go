package mcp

import (
	"context"
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/MikkoParkkola/trvl/internal/baggage"
	"github.com/MikkoParkkola/trvl/internal/counterfactual"
	"github.com/MikkoParkkola/trvl/internal/flights"
	"github.com/MikkoParkkola/trvl/internal/hacks"
	"github.com/MikkoParkkola/trvl/internal/models"
	"github.com/MikkoParkkola/trvl/internal/points"
	"github.com/MikkoParkkola/trvl/internal/preferences"
	"github.com/MikkoParkkola/trvl/internal/pricesignal"
	"github.com/MikkoParkkola/trvl/internal/seaturl"
	"github.com/MikkoParkkola/trvl/internal/travelctx"
	"github.com/MikkoParkkola/trvl/internal/tripsearch"
)

// dispatchFlightSearchFunc is the provider call, swappable in tests.
var dispatchFlightSearchFunc = dispatchFlightSearch

// --- Tool definitions ---

func searchFlightsTool() ToolDef {
	return ToolDef{
		Name:        "search_flights",
		Title:       "Search Flights",
		Description: "Search flights via Google Flights, and on compatible one-way searches also include Kiwi virtual-interlining results with explicit self-connect warnings. Returns real-time pricing, durations, stops, and leg details for a given route and date. IMPORTANT: call get_preferences before your first search in a conversation to load the user's home airport and flight preferences. If the profile is empty, interview the user first — get_preferences returns instructions. Use home_airports as default origin when the user doesn't specify where from. EXTRA SIGNALS (use them when present): the response may include `price_position` — where today's fare sits in this route's own history (band low/typical/high + a buy/wait verdict, only when `confident` is true; otherwise say there is not enough history and do not assert a trend); and `savings` — call-free money-saving options (cheaper same-day fares, vs-history, depart-a-nearby-date shift-day, and routes pre-computed by the user's watch monitor). Each saving has `call_free` and an `as_of` time; surface them to the user but never present a stale `as_of` as a live quote. These cost no extra searches; you do not need to (and cannot) request a deeper fan-out from this tool.",
		InputSchema: InputSchema{
			Type: "object",
			Properties: map[string]Property{
				"origin":              {Type: "string", Description: "Departure airport IATA code or city name (e.g., HEL, JFK, Paris, Tokyo). OPTIONAL: if omitted, trvl resolves the origin from the user's saved home airport, then best-effort from their current location (geo-IP). Cities in trvl's airport list resolve to their primary airport; for any other city pass the IATA code."},
				"destination":         {Type: "string", Description: "Arrival airport IATA code or city name (e.g., NRT, LAX, London, Barcelona). Cities in trvl's airport list resolve to their primary airport; for any other city pass the IATA code."},
				"departure_date":      {Type: "string", Description: "Departure date in YYYY-MM-DD format"},
				"return_date":         {Type: "string", Description: "Return date in YYYY-MM-DD format for round-trip (omit for one-way)"},
				"cabin_class":         {Type: "string", Description: "Cabin class: economy, premium_economy, business, or first (default: economy)"},
				"max_stops":           {Type: "string", Description: "Maximum stops: any, nonstop, one_stop, or two_plus (default: any)"},
				"sort_by":             {Type: "string", Description: "Sort order: cheapest, duration, departure, or arrival (default: cheapest)"},
				"alliances":           {Type: "string", Description: "Filter by airline alliance (comma-separated): STAR_ALLIANCE, ONEWORLD, SKYTEAM (default: no filter)"},
				"depart":              {Type: "string", Description: "Departure window, local time: 09:00-12:00, 09:00- or -12:00"},
				"arrive":              {Type: "string", Description: "Landing window, same form"},
				"return_depart":       {Type: "string", Description: "Departure window of the return flight, same form"},
				"return_arrive":       {Type: "string", Description: "Landing window of the return flight, same form"},
				"max_price":           {Type: "integer", Description: "Maximum price in whole units of the ranking currency (the `currency` argument; when not given, your display currency, EUR by default), compared with the total for all travellers; 0 = no limit. Each fare is converted to that currency first, and a fare that cannot be converted is listed apart, not filtered."},
				"max_duration":        {Type: "integer", Description: "Longest travel time in minutes, layovers included; each direction of a round trip on its own (0 = no limit)"},
				"exclude_basic":       {Type: "boolean", Description: "Exclude basic economy fares (default: false). Server-side filter."},
				"less_emissions":      {Type: "boolean", Description: "Only show flights with lower CO2 emissions (default: false)"},
				"carry_on_bags":       {Type: "integer", Description: "Require N carry-on bags included in price (0 = no filter, 1 = require carry-on). Server-side price recalculation."},
				"checked_bags":        {Type: "integer", Description: "Checked bags pricing hint (0 = default, 1+ = recalculate prices including N checked bags). Changes price display, does not remove flights. Use require_checked_bag for actual filtering."},
				"require_checked_bag": {Type: "boolean", Description: "Only show flights with ≥1 free checked bag included (default: false). Client-side post-filter on response data."},
				"currency":            {Type: "string", Description: "Currency every fare is converted to, compared and budgeted in (ISO 4217, e.g. USD, EUR, JPY); it is also sent to Google as the market. Empty = your display currency (EUR by default)."},
				// Mental-model filter args — parity with plan_flight_bundle/hunt_interactive
				// so agents using the lower-level search_flights still get Mikko's filter stack.
				"min_layover_minutes": {Type: "integer", Description: "Only keep flights with a layover of at least N minutes (0 = no duration constraint)"},
				"layover_at":          {Type: "array", Items: &Property{Type: "string"}, Description: "Restrict qualifying layovers to these IATA codes (empty = any airport)"},
				"no_early_connection": {Type: "boolean", Description: "Drop flights whose post-overnight leg departs before preferences.early_connection_floor (default 10:00)."},
				"lounge_required":     {Type: "boolean", Description: "Drop flights that connect at an airport where Priority Pass lists no lounge."},
				"first_result":        {Type: "boolean", Description: "Return only the first result with a valid price after sorting. Combine with sort_by to get e.g. the shortest priced flight (duration) or cheapest. Default: false."},
				"airline":             {Type: "array", Items: &Property{Type: "string"}, Description: "Restrict results to these airline IATA codes (e.g. AY, AF, KL). Accepts a JSON array or a comma-separated string. Empty = no filter. Mirrors the CLI --airline flag: the codes are passed to the provider and the results are also narrowed post-search to flights with at least one matching leg."},
				"provider":            {Type: "string", Description: "Flight provider, or a comma-separated list of providers to run side by side (merged; one slow provider never blocks the rest; google and kiwi cannot be listed). Empty (default) = Google Flights + Kiwi + Skiplagged merge, 'skiplagged' = Skiplagged MCP only (hidden-city + virtual-interlining defaults), 'afklm' (aliases: af-klm, airfranceklm) = Air France-KLM Offers API only (opt-in, native round-trip fares; requires a credential), ryanair, wizzair, transavia, easyjet, vueling, norwegian = that low-cost carrier. Use a solo provider when you want to cross-validate candidates."},
				"provider_timeout":    {Type: "string", Description: "Time budget per provider as a duration, e.g. \"8s\". Empty = TRVL_PROVIDER_TIMEOUT, else 20s. A provider over budget reports status timeout in provider_statuses."},
				"seat_preference":     {Type: "string", Description: "Seat to write onto an existing booking URL: window or aisle. Applied only when the host is kiwi.com (query seat) or klm.com (query seatPreference). An empty URL, and every other host, stays unchanged."},
			},
			Required: []string{"destination", "departure_date"},
		},
		OutputSchema: flightSearchOutputSchema(),
		Annotations: &ToolAnnotations{
			Title:          "Search Flights",
			ReadOnlyHint:   true,
			IdempotentHint: true,
			OpenWorldHint:  true,
		},
	}
}

func searchDatesTool() ToolDef {
	return ToolDef{
		Name:        "search_dates",
		Title:       "Search Flight Dates",
		Description: "Find the cheapest flight prices across a date range. Returns one price per departure date, useful for finding the best travel dates.",
		InputSchema: InputSchema{
			Type: "object",
			Properties: map[string]Property{
				"origin":        {Type: "string", Description: "Departure airport IATA code or city name (e.g., HEL, JFK, Paris, Tokyo). Cities in trvl's airport list resolve to their primary airport; for any other city pass the IATA code."},
				"destination":   {Type: "string", Description: "Arrival airport IATA code or city name (e.g., NRT, LAX, London, Barcelona). Cities in trvl's airport list resolve to their primary airport; for any other city pass the IATA code."},
				"start_date":    {Type: "string", Description: "Start of date range in YYYY-MM-DD format"},
				"end_date":      {Type: "string", Description: "End of date range in YYYY-MM-DD format"},
				"trip_duration": {Type: "integer", Description: "Trip duration in days for round-trip (omit for one-way)"},
				"is_round_trip": {Type: "boolean", Description: "Whether to search round-trip fares (default: false)"},
			},
			Required: []string{"origin", "destination", "start_date", "end_date"},
		},
		OutputSchema: dateSearchOutputSchema(),
		Annotations: &ToolAnnotations{
			Title:          "Search Flight Dates",
			ReadOnlyHint:   true,
			IdempotentHint: true,
			OpenWorldHint:  true,
		},
	}
}

// --- Tool handlers ---

// milesEarningInfo is the miles a fare earns in one frequent-flyer programme.
type milesEarningInfo struct {
	Program     string `json:"program"`
	MilesEarned int    `json:"miles_earned"`
	Method      string `json:"method"` // "revenue" or "distance"
}

// enrichedFlight is a flight with its all-in cost and miles. Like the reply
// type below it is declared here so the usage recorder can name the reply.
type enrichedFlight struct {
	models.FlightResult
	AllInCost    float64            `json:"all_in_cost,omitempty"`
	BagBreakdown string             `json:"bag_breakdown,omitempty"`
	MilesEarned  []milesEarningInfo `json:"miles_earned,omitempty"`
	MilesValue   float64            `json:"miles_value,omitempty"` // cents-per-mile if redeemed at this price
}

// enrichedFlightSearchResult is the structured reply of search_flights. It is
// declared here, not inside the handler, so the usage recorder can read its
// Success, Error and Count.
type enrichedFlightSearchResult struct {
	Success  bool             `json:"success"`
	Count    int              `json:"count"`
	TripType string           `json:"trip_type"`
	Flights  []enrichedFlight `json:"flights"`
	// UnrankedFares are fares with no currency or no exchange rate to the
	// ranking currency: shown apart, never ranked or counted.
	UnrankedFares []models.FlightResult `json:"unranked_fares,omitempty"`
	// UnrankedOmitted counts the fares shown apart that the bounded list holds back.
	UnrankedOmitted int `json:"unranked_omitted,omitempty"`
	// BudgetNote says, when the price limit alone left no fare, what is above it.
	BudgetNote string `json:"budget_note,omitempty"`
	// CurrencyNote says, when no exchange rate existed, that the fares are
	// ranked in their own currency instead of the chosen one.
	CurrencyNote string `json:"currency_note,omitempty"`
	// LoungeNote names the connection airports whose lounges could not be
	// checked; their flights stay in the list.
	LoungeNote     string                  `json:"lounge_note,omitempty"`
	Error          string                  `json:"error,omitempty"`
	Suggestions    []Suggestion            `json:"suggestions,omitempty"`
	Hacks          []hacks.Hack            `json:"hacks,omitempty"`
	HackSaving     *models.HackSaving      `json:"hack_saving,omitempty"`
	BookingContext *bookingContext         `json:"booking_context,omitempty"`
	PricePosition  *pricesignal.Position   `json:"price_position,omitempty"`
	Savings        []counterfactual.Saving `json:"savings,omitempty"`
	Destination    *models.DestinationInfo `json:"destination,omitempty"`
	// MatrixURL and MatrixNote: the same search on ITA Matrix, for the user's
	// own browser, and the sentence that goes with it (MIK-11550).
	MatrixURL  string `json:"matrix_url,omitempty"`
	MatrixNote string `json:"matrix_note,omitempty"`
	// Kept so a partial search shows which providers failed and why
	// (MIK-7989); dropping them made failed providers invisible.
	ProviderStatuses []models.ProviderStatus `json:"provider_statuses,omitempty"`
	Completeness     models.Completeness     `json:"completeness,omitempty"`
	// BudgetOmitted counts flights the 50 KB reply budget left out.
	BudgetOmitted int `json:"budget_omitted,omitempty"`
}

func handleSearchFlights(ctx context.Context, args map[string]any, elicit ElicitFunc, sampling SamplingFunc, progress ProgressFunc) ([]ContentBlock, interface{}, error) {
	// Origin is optional: resolve from explicit arg > saved home airport >
	// geo-IP. This makes the MCP surface location-aware by default, matching
	// the CLI. Geo network lookup is gated by the same env kill-switches as
	// the rest of trvl (TRVL_NO_GEO / CI detection) via travelctx.
	origin, dest, originSource, err := resolveDestOriginOptional(ctx, args, true)
	if err != nil {
		return nil, nil, err
	}

	// origin/dest may be comma-separated multi-airport lists. The flight search
	// fans out across all of them, but the scalar enrichments below (profile
	// hints, miles earned, fuel-surcharge + hack detectors, booking context)
	// are keyed by a single IATA code — feed them the primary (first) airport
	// so they do not misfire on a comma string.
	primaryOrigin := primaryAirport(origin)
	primaryDest := primaryAirport(dest)

	date, err := validateDateCtx(ctx, args, "departure_date")
	if err != nil {
		return nil, nil, err
	}

	// Validate return date if provided.
	if ret := argString(args, "return_date"); ret != "" {
		if err := models.ValidateDateAt(ret, invocationNow(ctx)); err != nil {
			return nil, nil, fmt.Errorf("invalid return_date: %w", err)
		}
	}

	opts := flights.SearchOptions{
		ReturnDate:        argString(args, "return_date"),
		MaxPrice:          argInt(args, "max_price", 0),
		MaxDuration:       argInt(args, "max_duration", 0),
		ExcludeBasic:      argBool(args, "exclude_basic", false),
		Alliances:         argStringSlice(args, "alliances"),
		LayoverAt:         argStringSlice(args, "layover_at"),
		MinLayover:        argInt(args, "min_layover_minutes", 0),
		Airlines:          argStringSlice(args, "airline"),
		DepartAfter:       argString(args, "depart_after"),
		DepartBefore:      argString(args, "depart_before"),
		LessEmissions:     argBool(args, "less_emissions", false),
		CarryOnBags:       argInt(args, "carry_on_bags", 0),
		CheckedBags:       argInt(args, "checked_bags", 0),
		RequireCheckedBag: argBool(args, "require_checked_bag", false),
		FirstResult:       argBool(args, "first_result", false),
		Currency:          argString(args, "currency"),
	}

	for _, code := range opts.LayoverAt {
		if err := models.ValidateIATA(strings.ToUpper(strings.TrimSpace(code))); err != nil {
			return nil, nil, fmt.Errorf("invalid layover_at: %w", err)
		}
	}

	// depart_after and depart_before are the older way to write depart.
	if err := opts.SetTimeWindows(argString(args, "depart"), argString(args, "arrive"), argString(args, "return_depart"), argString(args, "return_arrive")); err != nil {
		return nil, nil, err
	}

	if cc := argString(args, "cabin_class"); cc != "" {
		parsed, err := models.ParseCabinClass(cc)
		if err != nil {
			return nil, nil, fmt.Errorf("invalid cabin_class: %w", err)
		}
		opts.CabinClass = parsed
	}

	if ms := argString(args, "max_stops"); ms != "" {
		parsed, err := models.ParseMaxStops(ms)
		if err != nil {
			return nil, nil, fmt.Errorf("invalid max_stops: %w", err)
		}
		opts.MaxStops = parsed
	}

	if sb := argString(args, "sort_by"); sb != "" {
		parsed, err := models.ParseSortBy(sb)
		if err != nil {
			return nil, nil, fmt.Errorf("invalid sort_by: %w", err)
		}
		opts.SortBy = parsed
	}

	prefsForSuppression, _ := preferences.Load() //nolint:errcheck
	opts.SuppressedHacks = prefsForSuppression.SuppressedHacks

	// Apply travel-profile hints as pre-search defaults — only when the caller
	// has not set the corresponding parameter explicitly.
	//
	// DELIBERATE SURFACE-SPECIFIC DECISION (do not "unify" this away): the
	// pre-search profile→opts seeding is intentionally MCP-only. It is driven by
	// the persisted travel *profile* (internal/profile.TravelProfile, learned
	// from booking history) which the CLI deliberately does NOT consult — the
	// CLI takes its search parameters only from explicit flags. The policy that
	// BOTH surfaces must run identically is the POST-search preference chain
	// (flights.ApplySharedFlightPolicy, below), not this profile-hint seeding.
	//
	// IMPORTANT: PreferredAlliance is intentionally NOT auto-applied as a
	// hard `Alliances` filter. Doing so silently disables Kiwi and
	// Skiplagged in the multi-provider merge (their eligibility checks bail
	// when `len(opts.Alliances) > 0`), and over-narrows Google Flights to
	// alliance-only routes. The profile alliance hint stays available for
	// downstream ranking / UI surfacing; if a caller really wants a hard
	// alliance filter they pass `alliances` explicitly. Reverted as part of
	// the merge-zero-results regression (default search returned 0 flights
	// when the user's profile had a preferred alliance set).
	//
	// IMPORTANT: MaxPrice is likewise NOT auto-applied from the profile hint
	// (issue #452). opts.MaxPrice is a HARD post-fetch ceiling applied inside
	// the merge/filter pipeline AFTER each provider's raw fetch count is already
	// recorded in provider_statuses, so a route priced above the user's
	// historical average silently collapsed the merged result down to whichever
	// provider fit under the ceiling — with no signal in the response. Only
	// CabinClass is also explicit-only. Applying a premium profile here changes
	// the provider query and can exclude economy-only LCC providers, so identical
	// CLI and MCP parameters would not search the same provider set (MIK-6878).
	// Persisted profile hints are intentionally not loaded here. The helper
	// below is retained as the explicit policy seam and regression-test target,
	// but it is a no-op: identical CLI and MCP parameters must search the same
	// provider set, and loading a profile only to discard every hint adds I/O to
	// every request without changing the result.
	// MaxPrice is intentionally NOT auto-applied as a hard filter — see the
	// note above about PreferredAlliance. AvgFlightPrice*1.5 is a coarse,
	// route-agnostic-ish ceiling; on a route priced above the user's
	// historical average (e.g. a long-haul the user rarely books) it can
	// silently discard the majority of legitimately fetched, on-budget
	// inventory from every provider except the cheapest one — while
	// provider_statuses still reports those providers "ok" (the filter runs
	// after fetch, inside filterFlightResults), making the truncation
	// invisible to the caller. This also breaks CLI parity: the CLI flights
	// command never applies profile hints. Root cause of MIK issue #452
	// (search_flights returning 4 kiwi-only flights instead of the full
	// 106-flight multi-provider set for identical params). If a caller wants
	// a price ceiling they pass `max_price` explicitly, or set an explicit
	// preferences.BudgetFlightMax (applied uniformly to both CLI and MCP
	// below via FilterFlightsByBudget).

	result, err := dispatchFlightSearchFunc(ctx, args, origin, dest, date, opts)
	if err != nil {
		if result != nil {
			return nil, nil, withProviderFailures(err, result.ProviderStatuses)
		}
		return nil, nil, err
	}

	// Apply the shared budget/time/bag preference policy — single source of
	// truth in flights.ApplySharedFlightPolicy, identical to the CLI surface
	// (cmd/trvl/flights.go) so the two cannot drift. An explicit max_price arg
	// skips the preference budget filter (the core already applied that ceiling),
	// matching the CLI's --max-price behavior.
	prefs, _ := preferences.Load()
	_, explicitMaxPrice := args["max_price"]
	flights.ApplySharedFlightPolicy(ctx, result, prefs, explicitMaxPrice)

	// The ITA Matrix link of the final request (MIK-11550). It is left out
	// under any limit Matrix cannot carry: the lounge filter and the saved
	// budget or time window here, the rest in the request itself.
	matrixLimits := flights.SavedLimitNames(prefs, explicitMaxPrice)
	if argBool(args, "lounge_required", false) {
		matrixLimits = append(matrixLimits, "lounge access")
	}
	if argBool(args, "no_early_connection", false) {
		matrixLimits = append(matrixLimits, "early connections")
	}
	flights.AttachMatrixLink(result, flights.ParseAirports(origin), flights.ParseAirports(dest), date, opts, matrixLimits)

	loungeNote := ""
	// Apply Mikko-mental-model filters when the caller set them. Parity with
	// plan_flight_bundle — lets agents stick with search_flights and still
	// get the filter stack.
	if result != nil && result.Success {
		// Airline restriction (CLI --airline parity). opts.Airlines was already
		// passed to the provider as a server-side hint; narrow deterministically
		// here so the response only contains flights with a matching leg, even
		// when a provider returns near-matches.
		if len(opts.Airlines) > 0 {
			result.Flights = flights.FilterByAirline(result.Flights, opts.Airlines)
			result.UnrankedFares = flights.FilterByAirline(result.UnrankedFares, opts.Airlines)
			result.Count = len(result.Flights)
		}
		loungeNote = applyConnectionFilters(ctx, args, prefs, result)
	}

	// --first: trim to single best-priced result. Runs last so mental-model
	// filters narrow candidates before we pick one.
	if opts.FirstResult && result != nil && result.Success {
		result.Flights = flights.FirstPricedResult(result.Flights)
		result.Count = len(result.Flights)
	}

	// Enrich flights with all-in cost (base fare + baggage - FF benefits).
	// Miles earning info per FF programme.
	enrichedFlights := make([]enrichedFlight, len(result.Flights))
	if prefs != nil && result.Success {
		needCheckedBag := !prefs.CarryOnOnly
		needCarryOn := true
		var ffStatuses []baggage.FFStatus
		for _, fp := range prefs.FrequentFlyerPrograms {
			ffStatuses = append(ffStatuses, baggage.FFStatus{
				Alliance: fp.Alliance,
				Tier:     fp.Tier,
			})
		}

		// Determine cabin class for earning estimation.
		cabinClass := "economy"
		if cc := argString(args, "cabin_class"); cc != "" {
			cabinClass = cc
		}

		for i, f := range result.Flights {
			enrichedFlights[i].FlightResult = f
			airlineCode := ""
			if len(f.Legs) > 0 {
				airlineCode = f.Legs[0].AirlineCode
			}
			// The baggage fees are in euro: the shared helper converts them into
			// the fare's currency, and reports a fee it cannot convert, for which
			// no all-in cost is shown.
			if allIn, breakdown, rated := flights.AllInCostIn(ctx, f.Price, f.Currency, airlineCode, needCheckedBag, needCarryOn, ffStatuses, opts.Party()); airlineCode != "" && rated {
				if breakdown != "" {
					enrichedFlights[i].AllInCost = allIn
					enrichedFlights[i].BagBreakdown = breakdown
				}
				// Refine the comparable price with the user's FF benefits +
				// checked-bag preference (overrides the carry-on baseline set in
				// the flights layer). MIK-4962.
				if allIn > 0 {
					enrichedFlights[i].ComparablePrice = allIn
					enrichedFlights[i].ComparableBreakdown = breakdown
				}
			}

			// Miles earning estimate per FF programme.
			if airlineCode != "" {
				for _, ff := range prefs.FrequentFlyerPrograms {
					est := points.EstimateMilesEarned(primaryOrigin, primaryDest, cabinClass, airlineCode, ff.Alliance, f.Price)
					if est.Miles > 0 {
						programLabel := ff.ProgramName
						if programLabel == "" {
							programLabel = est.Program
						}
						enrichedFlights[i].MilesEarned = append(enrichedFlights[i].MilesEarned, milesEarningInfo{
							Program:     programLabel,
							MilesEarned: est.Miles,
							Method:      est.Method,
						})
					}
				}
			}
		}
	} else {
		for i, f := range result.Flights {
			enrichedFlights[i].FlightResult = f
		}
	}

	// Build suggestions for progressive disclosure.
	suggestions := flightSuggestions(result, origin, dest, date, opts)

	// Run zero-API-call hack detectors for auto-tips.
	var flightHacks []hacks.Hack
	if result.Success && len(result.Flights) > 0 {
		cheapestAt, _ := flightSummaryPicks(result.Flights)
		cheapest := result.Flights[cheapestAt]
		hackCurrency := cheapest.Currency
		if hackCurrency == "" {
			hackCurrency = "EUR"
		}

		hackInput := hacks.DetectorInput{
			Origin:      primaryOrigin,
			Destination: primaryDest,
			Date:        date,
			ReturnDate:  opts.ReturnDate,
			Currency:    hackCurrency,
			NaivePrice:  cheapest.Price,
			Passengers:  1,
		}
		flightHacks = hacks.DetectFlightTips(ctx, hackInput)

		// Fuel surcharge — collect airline codes from results.
		airlineCodeSet := make(map[string]bool)
		for _, f := range result.Flights {
			for _, leg := range f.Legs {
				if leg.AirlineCode != "" {
					airlineCodeSet[leg.AirlineCode] = true
				}
			}
		}
		if len(airlineCodeSet) > 0 {
			var codes []string
			for code := range airlineCodeSet {
				codes = append(codes, code)
			}
			flightHacks = append(flightHacks, hacks.DetectFuelSurcharge(primaryOrigin, primaryDest, codes)...)
		}

		// Sort by savings descending, then type for deterministic ordering.
		sort.Slice(flightHacks, func(i, j int) bool {
			if flightHacks[i].Savings != flightHacks[j].Savings {
				return flightHacks[i].Savings > flightHacks[j].Savings
			}
			return flightHacks[i].Type < flightHacks[j].Type
		})

		// Cap at 3.
		if len(flightHacks) > 3 {
			flightHacks = flightHacks[:3]
		}
	}

	// MIK-6229/6234: log price history + compute price-position signal and
	// call-free counterfactual savings. Best-effort: errors are silently
	// discarded so a store failure never breaks the search.
	// Single O/D only: a search over several airports has no one route its
	// cheapest fare belongs to, so it is neither logged nor positioned. The
	// check is the one dispatch uses to pick SearchMultiAirport.
	var pricePos *pricesignal.Position
	var cfSavings []counterfactual.Saving
	if !multiAirportRoute(flights.ParseAirports(origin), flights.ParseAirports(dest)) {
		pricePos, cfSavings = flightPriceSignals(primaryOrigin, primaryDest, date, opts.ReturnDate, opts.Party(), result)
	}

	// Build structured response.
	resp := enrichedFlightSearchResult{
		Success:          result.Success,
		Count:            result.Count,
		TripType:         result.TripType,
		Flights:          enrichedFlights,
		UnrankedFares:    result.UnrankedFares,
		UnrankedOmitted:  result.UnrankedOmitted,
		BudgetNote:       result.BudgetNote,
		CurrencyNote:     result.CurrencyNote,
		LoungeNote:       loungeNote,
		Error:            result.Error,
		Suggestions:      suggestions,
		Hacks:            flightHacks,
		HackSaving:       result.HackSaving,
		BookingContext:   buildBookingContext(date, primaryOrigin, originSource),
		PricePosition:    pricePos,
		Savings:          cfSavings,
		ProviderStatuses: result.ProviderStatuses,
		Completeness:     result.Completeness,
		MatrixURL:        result.MatrixURL,
		MatrixNote:       result.MatrixNote,
	}
	// Best-effort destination intelligence for the arrival on the default flight
	// search path: weather, safety, holidays, currency, country facts inline,
	// with no extra switch. Geocodes the user-supplied destination (city name or
	// airport code). Silent degrade — never blocks the search.
	resp.Destination = enrichDestination(ctx, argString(args, "destination"), models.DateRange{CheckIn: date, CheckOut: opts.ReturnDate})
	if seat := strings.TrimSpace(argString(args, "seat_preference")); seat != "" {
		for i := range enrichedFlights {
			enrichedFlights[i].BookingURL = seaturl.Apply(enrichedFlights[i].BookingURL, seat)
		}
	}

	// The summary describes every flight found; when the 50 KB reply budget
	// cuts the list, the lowest-ranked rows go first and the flights the
	// summary names stay. Rows are indices into enrichedFlights.
	summary := flightSummary(result, origin, dest)
	if loungeNote != "" {
		summary += " " + loungeNote
	}
	idx := make([]int, len(enrichedFlights))
	pinned := map[int]bool{}
	for i := range idx {
		idx[i] = i
	}
	if len(result.Flights) > 0 {
		cheapest, nonstop := flightSummaryPicks(result.Flights)
		pinned[cheapest], pinned[nonstop] = true, true
	}
	return fitReply(idx, dropTail(func(i int) bool { return pinned[i] }), func(shown []int, trimmed bool) (string, any) {
		view := resp
		if !trimmed {
			return summary, view
		}
		view.Flights = make([]enrichedFlight, len(shown))
		for j, i := range shown {
			view.Flights[j] = enrichedFlights[i]
		}
		view.Count, view.BudgetOmitted = len(shown), len(enrichedFlights)-len(shown)
		return summary + budgetNote(len(shown), len(enrichedFlights), "flights", "max_stops, airline, max_price or sort_by"), view
	})
}

// applyConnectionFilters runs the lounge and early-connection filters the
// caller asked for over every fare of result. The returned note names the
// airports whose lounges could not be checked, and is empty when all were.
func applyConnectionFilters(ctx context.Context, args map[string]any, prefs *preferences.Preferences, result *models.FlightSearchResult) string {
	req := tripsearch.Request{
		LoungeRequired:    argBool(args, "lounge_required", false),
		NoEarlyConnection: argBool(args, "no_early_connection", false),
	}
	var log, unranked tripsearch.FilterLog
	result.Flights, log = tripsearch.ApplyFilters(ctx, result.Flights, req, prefs)
	result.UnrankedFares, unranked = tripsearch.ApplyFilters(ctx, result.UnrankedFares, req, prefs)
	result.Count = len(result.Flights)
	unchecked := append(log.LoungeAccess.Unchecked, unranked.LoungeAccess.Unchecked...)
	if len(unchecked) == 0 {
		return ""
	}
	slices.Sort(unchecked)
	return "Lounges could not be checked at " + strings.Join(slices.Compact(unchecked), ", ") + "; flights through there are kept."
}

// bookingContext is the time-and-place context attached to a flight search
// result so an AI agent can reason about WHEN the search happened (booking
// lead time materially affects fares) and HOW the origin was determined.
type bookingContext struct {
	// SearchedAt is the local time the search ran (RFC3339).
	SearchedAt string `json:"searched_at"`
	// Timezone is the IANA name for SearchedAt.
	Timezone string `json:"timezone"`
	// LeadTimeDays is whole days from now to departure (negative = past).
	LeadTimeDays int `json:"lead_time_days"`
	// BookingWindow is the coarse band: last_min / short / sweet_spot / ...
	BookingWindow string `json:"booking_window"`
	// Advisory is a one-line human-facing nudge, empty for the neutral case.
	Advisory string `json:"advisory,omitempty"`
	// OriginSource reports how the origin was resolved: explicit / preferences
	// / geoip. Lets the agent disclose "I used your home airport" vs "detected
	// from your location".
	OriginSource string `json:"origin_source,omitempty"`
}

// buildBookingContext assembles the time/place context for a search. It uses
// the system clock (no network) and the date string already validated by the
// caller. Returns nil only if the date cannot be parsed, in which case the
// field is simply omitted.
func buildBookingContext(date, origin string, originSource travelctx.Source) *bookingContext {
	tctx := travelctx.Resolve(context.Background(), nil, travelctx.Options{
		ExplicitOrigin: origin,
		AllowGeoIP:     false, // time only; origin already resolved upstream
	})
	bc := &bookingContext{
		SearchedAt:   tctx.Now.Format(time.RFC3339),
		Timezone:     tctx.Timezone,
		OriginSource: string(originSource),
	}
	dep, derr := time.ParseInLocation("2006-01-02", date, tctx.Now.Location())
	if derr != nil {
		// No lead-time math possible; still return the time context.
		return bc
	}
	lead := tctx.LeadTimeDays(dep)
	window := travelctx.ClassifyWindow(lead)
	bc.LeadTimeDays = lead
	bc.BookingWindow = string(window)
	bc.Advisory = window.Advisory()
	return bc
}
