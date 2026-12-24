package mcp

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/MikkoParkkola/trvl/internal/flights"
	"github.com/MikkoParkkola/trvl/internal/models"
	"github.com/MikkoParkkola/trvl/internal/profile"
	"github.com/MikkoParkkola/trvl/internal/searchctx"
)

// applyFlightProfileHints layers profile-derived defaults onto opts, but only
// for parameters the caller did not set explicitly.
//
// IMPORTANT: PreferredAlliance (and, by the same reasoning, MaxPrice) are
// intentionally NOT auto-applied as hard filters here:
//
//   - Alliances: auto-applying the user's dominant alliance silently disables
//     Kiwi and Skiplagged in the multi-provider merge (their eligibility
//     checks bail when `len(opts.Alliances) > 0`) and over-narrows Google
//     Flights to alliance-only routes. Reverted as part of the
//     merge-zero-results regression (default search returned 0 flights when
//     the user's profile had a preferred alliance set).
//   - MaxPrice: AvgFlightPrice*1.5 is a coarse historical-average ceiling.
//     On a route priced above the user's average (e.g. a long-haul they
//     rarely book), auto-applying it as a hard `flights.SearchOptions.MaxPrice`
//     silently discards the majority of legitimately fetched inventory from
//     every provider except the cheapest one, while provider_statuses still
//     reports those providers "ok" (the filter runs after fetch). It also
//     breaks CLI parity: `cmd/trvl` never applies profile hints. Root cause
//     of the search_flights truncation bug (MCP returned 4 kiwi-only flights
//     instead of the full 106-flight multi-provider set for identical
//     params).
//
// CabinClass is intentionally not auto-applied either. Although it narrows the
// provider query rather than post-filtering results, that query shaping can
// skip economy-only providers and violates CLI/MCP parity for identical
// parameters (MIK-6878). The hint remains available to recommendation layers;
// search_flights only applies an explicit cabin_class argument.
func applyFlightProfileHints(opts flights.SearchOptions, args map[string]any, hints profile.FlightSearchHints) flights.SearchOptions {
	_ = args
	_ = hints
	return opts
}

// argProviderTimeout reads the optional provider_timeout argument, a duration
// string such as "8s". Absent, empty or zero means the default budget (zero).
func argProviderTimeout(args map[string]any) (time.Duration, error) {
	raw := strings.TrimSpace(argString(args, "provider_timeout"))
	if raw == "" {
		return 0, nil
	}
	d, err := time.ParseDuration(raw)
	if err != nil || d < 0 {
		return 0, fmt.Errorf("invalid provider_timeout %q: want a duration such as \"8s\" (zero = default)", raw)
	}
	return d, nil
}

// dispatchFlightSearch routes a search_flights call. An empty `provider`
// (or default) runs the default Google Flights + Kiwi +
// Skiplagged merge in `flights.SearchFlights` (AFKLM is opportunistically
// merged for round-trips when a credential is present; see
// searchRoundTripComposed). Any other value, one provider or a comma list,
// runs through flights.SearchProviders, the single place that knows the
// provider names.
func dispatchFlightSearch(ctx context.Context, args map[string]any, origin, dest, date string, opts flights.SearchOptions) (*models.FlightSearchResult, error) {
	providerList, err := flights.ParseProviderList(argString(args, "provider"))
	if err != nil {
		return nil, err
	}
	if opts.ProviderTimeout, err = argProviderTimeout(args); err != nil {
		return nil, err
	}
	// origin/dest are validated, possibly comma-separated multi-airport lists.
	// Split them so a search spanning >1 airport on either side fans out via
	// SearchMultiAirport (the same path the CLI uses), mirroring its routing.
	origins := flights.ParseAirports(origin)
	dests := flights.ParseAirports(dest)
	ctx = flights.WithGoogleGrant(ctx) // a tool call is one user action: one Google page (MIK-11488 RT.7)
	// The reply carries hack_saving and the fares it promotes, so the search
	// asks for a savings pass (MIK-11544).
	ctx = searchctx.WantSavings(ctx)
	if len(origins) == 0 || len(dests) == 0 {
		return nil, fmt.Errorf("origin and destination are required")
	}
	if len(providerList) > 0 {
		if len(origins) != 1 || len(dests) != 1 {
			return nil, fmt.Errorf("provider supports exactly one origin and one destination")
		}
		return flights.SearchProviders(ctx, providerList, origins[0], dests[0], date, opts)
	}
	if multiAirportRoute(origins, dests) {
		return flights.SearchAirportList(ctx, origins, dests, date, opts)
	}
	return flights.SearchFlights(ctx, origins[0], dests[0], date, opts)
}

// multiAirportRoute reports whether a search spans more than one airport on
// either side, in which case it must fan out via SearchMultiAirport rather
// than the single-route SearchFlights path.
func multiAirportRoute(origins, dests []string) bool {
	return len(origins) > 1 || len(dests) > 1
}

// primaryAirport returns the first airport code from a (possibly
// comma-separated multi-airport) origin/destination string. Used to feed the
// single-airport scalar enrichments without misfiring on a comma string.
func primaryAirport(s string) string {
	if i := strings.IndexByte(s, ','); i >= 0 {
		return strings.TrimSpace(s[:i])
	}
	return strings.TrimSpace(s)
}

// airportList splits a comma-separated airport argument into its codes.
func airportList(s string) []string {
	var out []string
	for _, code := range strings.Split(s, ",") {
		if code = strings.ToUpper(strings.TrimSpace(code)); code != "" {
			out = append(out, code)
		}
	}
	return out
}

// searchCalendar is the date search the dates tool runs; a test seam.
var searchCalendar = flights.SearchCalendar

func handleSearchDates(ctx context.Context, args map[string]any, elicit ElicitFunc, sampling SamplingFunc, progress ProgressFunc) ([]ContentBlock, interface{}, error) {
	origin, dest, err := validateOriginDest(args)
	if err != nil {
		return nil, nil, err
	}

	startDate := argString(args, "start_date")
	endDate := argString(args, "end_date")
	if startDate == "" || endDate == "" {
		return nil, nil, fmt.Errorf("start_date and end_date are required")
	}

	// Validate date range.
	if err := validateDateRangeCtx(ctx, startDate, endDate); err != nil {
		return nil, nil, err
	}

	tripLength := argInt(args, "trip_duration", 0)
	roundTrip := argBool(args, "is_round_trip", false)
	if tripLength < 0 {
		return nil, nil, fmt.Errorf("trip_duration must be zero or positive (got %d)", tripLength)
	}
	if roundTrip && tripLength <= 0 {
		return nil, nil, fmt.Errorf("round-trip date search requires a positive trip_duration (days between outbound and return)")
	}
	// A trip_duration only has meaning for round-trips; honor the intent
	// rather than silently ignoring it on a one-way search.
	if tripLength > 0 {
		roundTrip = true
	}

	opts := flights.CalendarOptions{
		FromDate:   startDate,
		ToDate:     endDate,
		TripLength: tripLength,
		RoundTrip:  roundTrip,
	}

	// SearchCalendar prices each date one by one (Kiwi, Skiplagged); it does
	// not call Google's calendar endpoint.
	result, err := searchCalendar(ctx, origin, dest, opts)
	if err != nil {
		return nil, nil, err
	}

	summary := fmt.Sprintf("Found prices for %d dates from %s to %s (%s to %s).",
		result.Count, origin, dest, startDate, endDate)
	// A failed range reads as a failure with its reason, never as "0 dates".
	if !result.Success {
		summary = fmt.Sprintf("Date search %s to %s (%s to %s) failed: %s.", origin, dest, startDate, endDate, result.Error)
	}
	if result.Count > 0 {
		cheapest := result.Dates[0]
		for _, d := range result.Dates[1:] {
			if d.Price > 0 && d.Price < cheapest.Price {
				cheapest = d
			}
		}
		summary += fmt.Sprintf(" Cheapest: %s %.0f on %s.", cheapest.Currency, cheapest.Price, cheapest.Date)
	}
	// A source the range did not ask is said in the text an agent reads,
	// not only in the structured result.
	if result.Note != "" {
		summary += " " + result.Note
	}
	if result.Partial != "" {
		summary += " " + result.Partial
	}

	content, err := buildAnnotatedContentBlocks(summary, result)
	if err != nil {
		return nil, nil, err
	}

	return content, result, nil
}
