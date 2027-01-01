package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/MikkoParkkola/trvl/internal/baggage"
	"github.com/MikkoParkkola/trvl/internal/cfprobe"
	"github.com/MikkoParkkola/trvl/internal/counterfactual"
	"github.com/MikkoParkkola/trvl/internal/deals"
	"github.com/MikkoParkkola/trvl/internal/flights"
	"github.com/MikkoParkkola/trvl/internal/hacks"
	"github.com/MikkoParkkola/trvl/internal/models"
	"github.com/MikkoParkkola/trvl/internal/preferences"
	"github.com/MikkoParkkola/trvl/internal/pricefeed"
	"github.com/MikkoParkkola/trvl/internal/pricesignal"
	"github.com/MikkoParkkola/trvl/internal/scoring"
	"github.com/MikkoParkkola/trvl/internal/travelctx"
	"github.com/spf13/cobra"
)

func flightsCmd() *cobra.Command {
	var (
		returnDate     string
		cabin          string
		maxStops       string
		sortBy         string
		airlines       []string
		adults         int
		format         string
		targetCurrency string
		compareCabins  bool
		explain        bool
		award          bool
		noGeo          bool
		awardCookies   string
		provider       string
		providerTO     time.Duration
		flightRailFly  bool
		deep           bool
		stealth        bool
		maxPrice       int
		maxDuration    int
		depart         string
		arrive         string
		returnDepart   string
		returnArrive   string
		alliances      []string
		layoverAt      []string
	)

	cmd := &cobra.Command{
		Use:   "flights [ORIGIN] DESTINATION DATE",
		Short: "Search flights between airports (supports multi-airport)",
		Long: `Search flights between airports on a specific date.

ORIGIN and DESTINATION are cities ("New York") or airport codes, comma-separated for several.
DATE is the departure date in YYYY-MM-DD format.

For fixed dates in economy or business, with any number of stops or non-stop
and no other filter, --format json also carries matrix_url: the same search on
ITA Matrix, to open in your browser (trvl sends nothing to Matrix). The
terminal shows it only when Google Flights gave no fares.

Examples:
  trvl flights HEL NRT 2026-06-15
  trvl flights AMS,EIN,ANR HEL,TKU,TLL 2026-06-15
  trvl flights HEL NRT 2026-06-15 --return 2026-06-22
  trvl flights HEL NRT 2026-06-15 --cabin business --stops nonstop`,
		Args: cobra.RangeArgs(2, 3),
		RunE: func(cmd *cobra.Command, args []string) error {
			// A --provider list is validated before anything else runs.
			providerList, err := flights.ParseProviderList(provider)
			if err != nil {
				return err
			}
			if providerTO < 0 {
				return fmt.Errorf("--provider-timeout must not be negative")
			}
			if len(providerList) > 0 && (award || compareCabins) {
				return fmt.Errorf("--provider cannot be combined with --award or --compare-cabins")
			}

			// Accept both "ORIGIN DEST DATE" (explicit) and "DEST DATE"
			// (origin auto-resolved from location/time context).
			var originArg, destArg, date string
			switch len(args) {
			case 3:
				originArg, destArg, date = args[0], args[1], args[2]
			default: // 2 args
				destArg, date = args[0], args[1]
			}

			// Resolve the ambient search context (current time + best-available
			// origin). Precedence: explicit ORIGIN > "home" keyword / saved home
			// airport > geo-IP (best-effort, opt-out via --no-geo / TRVL_NO_GEO).
			prefs, _ := preferences.Load() //nolint:errcheck // default prefs on error
			explicitForCtx := originArg
			if strings.EqualFold(strings.TrimSpace(originArg), "home") {
				explicitForCtx = "" // fall through to prefs/home resolution
			}
			tctx := travelctx.Resolve(cmd.Context(), prefs, travelctx.Options{
				ExplicitOrigin: explicitForCtx,
				AllowGeoIP:     !noGeo,
			})

			// Auto-fill the origin when the user didn't pass an explicit code
			// (2-arg form or the "home" keyword).
			autoResolved := false
			if explicitForCtx == "" && tctx.Origin.HasAirport() {
				originArg = tctx.Origin.Airport
				autoResolved = true
			}
			if strings.TrimSpace(originArg) == "" {
				return fmt.Errorf("no origin given and none could be resolved from your preferences or location; pass ORIGIN explicitly, e.g. `trvl flights HEL %s %s`", destArg, date)
			}
			if autoResolved && format != "json" {
				origName := tctx.Origin.City
				if origName == "" {
					origName = tctx.Origin.Airport
				}
				switch tctx.Origin.Source {
				case travelctx.SourcePrefs:
					_, _ = fmt.Fprintf(os.Stderr, "Origin %s (%s) — from your saved home airport.\n", tctx.Origin.Airport, origName)
				case travelctx.SourceGeoIP:
					_, _ = fmt.Fprintf(os.Stderr, "Origin %s (%s) — detected from your current location. Override with an explicit code or --no-geo.\n", tctx.Origin.Airport, origName)
				}
			}

			origins := flights.ParseFlightLocations(originArg)
			destinations := flights.ParseFlightLocations(destArg)

			// Surface the booking window: lead time is one of the strongest fare
			// levers, and trvl knows "now", so it can flag last-minute / too-early
			// searches without being asked.
			if format != "json" {
				if dep, derr := time.Parse("2006-01-02", date); derr == nil {
					if adv := travelctx.ClassifyWindow(tctx.LeadTimeDays(dep)).Advisory(); adv != "" {
						_, _ = fmt.Fprintf(os.Stderr, "%s\n", adv)
					}
				}
			}

			// Validate IATA codes up-front so invalid input fails fast with a
			// deterministic error, not via downstream provider HTTP calls. This
			// matches the pattern in when/grid/multicity/discover/weekend/explore
			// and keeps the default test suite network-free for negative paths.
			if len(origins) == 0 {
				return fmt.Errorf("invalid origin: %q: at least one IATA code required", originArg)
			}
			for _, code := range origins {
				if err := models.ValidateIATA(code); err != nil {
					return fmt.Errorf("invalid origin: %w", models.UnresolvedPlace(code))
				}
			}
			if len(destinations) == 0 {
				return fmt.Errorf("invalid destination: %q: at least one IATA code required", destArg)
			}
			for _, code := range destinations {
				if err := models.ValidateIATA(code); err != nil {
					return fmt.Errorf("invalid destination: %w", models.UnresolvedPlace(code))
				}
			}

			if award {
				if len(origins) != 1 || len(destinations) != 1 {
					return fmt.Errorf("--award supports exactly one origin and one destination")
				}
				return runAwardScan(cmd.Context(), origins[0], destinations[0], date, awardCookies, format)
			}

			cabinClass, err := models.ParseCabinClass(cabin)
			if err != nil {
				return fmt.Errorf("invalid cabin class: %w", err)
			}

			stops, err := models.ParseMaxStops(maxStops)
			if err != nil {
				return fmt.Errorf("invalid max stops: %w", err)
			}

			sort, err := models.ParseSortBy(sortBy)
			if err != nil {
				return fmt.Errorf("invalid sort order: %w", err)
			}

			opts := flights.SearchOptions{
				ReturnDate: returnDate,
				CabinClass: cabinClass,
				MaxStops:   stops,
				SortBy:     sort,
				Airlines:   airlines,
				Adults:     adults,
				Stealth:    stealth,
			}
			// The currency the user asked for ranks, budgets and shows every
			// fare; Google's market parameter is left alone.
			applyCurrencyFlags(&opts, targetCurrency, maxPrice)
			opts.MaxDuration = maxDuration
			for _, code := range layoverAt {
				code = strings.ToUpper(strings.TrimSpace(code))
				if err := models.ValidateIATA(code); err != nil {
					return fmt.Errorf("invalid --layover-at: %w", err)
				}
				opts.LayoverAt = append(opts.LayoverAt, code)
			}
			for _, a := range alliances {
				a = strings.ReplaceAll(strings.ToUpper(strings.TrimSpace(a)), " ", "_")
				if len(baggage.AllianceMembers(a)) == 0 {
					return fmt.Errorf("unknown alliance %q (STAR_ALLIANCE, ONEWORLD or SKYTEAM)", a)
				}
				opts.Alliances = append(opts.Alliances, a)
			}
			if err := opts.SetTimeWindows(depart, arrive, returnDepart, returnArrive); err != nil {
				return err
			}
			opts.ProviderTimeout = providerTO
			opts.SuppressedHacks = prefs.SuppressedHacks

			// --compare-cabins: search all cabin classes in parallel.
			if compareCabins {
				return runCabinComparison(cmd.Context(), origins, destinations, date, opts, format)
			}

			var result *models.FlightSearchResult
			if len(providerList) > 0 {
				if len(origins) != 1 || len(destinations) != 1 {
					return fmt.Errorf("--provider supports exactly one origin and one destination")
				}
			}
			arrivalDates := models.DateRange{CheckIn: date, CheckOut: returnDate}
			arrival, stopFacts := startArrivalFacts(cmd.Context(), destArg, arrivalDates)
			defer stopFacts()
			searchCtx := cmd.Context()
			if format != "json" { // a table can be added to; JSON is printed once
				searchCtx = flights.WithLateFares(searchCtx)
			}
			result, err = searchFlightsCommand(searchCtx, providerList, origins, destinations, date, opts)
			// The ITA Matrix link is built from the final request, and it is
			// left out under a saved limit Matrix cannot carry. It is set on
			// every path that returns a result, a failure's result included.
			matrixLimits := flights.SavedLimitNames(prefs, cmd.Flags().Changed("max-price"))
			if err != nil {
				failed := soloFailureResult(result, provider, err)
				flights.AttachMatrixLink(failed, origins, destinations, date, opts, matrixLimits)
				return reportFlightFailure(os.Stdout, format, failed, err)
			}
			flights.AttachMatrixLink(result, origins, destinations, date, opts, matrixLimits)

			// Apply the traveller's saved preferences as post-search filters via
			// the SINGLE shared policy function (flights.ApplySharedFlightPolicy),
			// the identical budget/time/bag chain the MCP surface runs
			// (mcp/tools_flights.go). Both surfaces call the same function so the
			// two cannot drift — the recurring bug class behind the #452 MaxPrice
			// truncation, the earlier PreferredAlliance regression, and the
			// pending CabinClass divergence.
			//
			// Explicit-flag precedence: when the user passes --max-price on the
			// command line, that explicit value already flows into opts.MaxPrice
			// (the server-side cap) and the shared policy skips the profile
			// BudgetFlightMax fallback so a stored preference never overrides an
			// explicit flag.
			flights.ApplySharedFlightPolicy(cmd.Context(), result, prefs, cmd.Flags().Changed("max-price"))

			// MIK-6229/6234: log the search and compute price-position + all
			// call-free savings via the shared pricefeed (single source shared
			// with the MCP path). Single-O/D only — a multi-airport search has no
			// canonical route key. Never breaks a search.
			var pricePos *pricesignal.Position
			var savings []counterfactual.Saving
			now := time.Now()
			if fr, ok := searchPriceFeed(origins, destinations, date, returnDate, opts.Party(), result, now); ok {
				pricePos = fr.Position
				savings = fr.Savings

				// MIK-6234 Tier 2: opt-in, budget-gated cold-route fan-out. The
				// probe lane is separate from interactive traffic; if exhausted
				// it refuses rather than issuing a silent fan-out.
				if in, priced := detectorInput(origins[0], destinations[0], date, returnDate, result.Flights, opts); deep && priced {
					probed, st := cfprobe.Default().Probe(now, func() []hacks.Hack {
						// Partial-sweep signalling is surfaced by `trvl hacks`;
						// here the hacks are supplementary savings notes on a
						// flight search, so a short sweep silently contributes
						// fewer of them rather than warning about a feature the
						// user did not ask for.
						found, _ := hacks.DetectAll(cmd.Context(), in)
						return found
					})
					savings = append(savings, probed...)
					if st == cfprobe.StatusBudgetExhausted {
						fmt.Fprintln(os.Stderr, "Note: deep counterfactual budget exhausted; showing call-free results only.")
					}
				}
			}

			// Cache best result for `trvl share --last`.
			if result != nil && result.Success && len(result.Flights) > 0 {
				f := result.Flights[0]
				airline := ""
				if len(f.Legs) > 0 {
					airline = f.Legs[0].Airline
				}
				if airline == "" {
					airline = flightProviderLabel(f)
				}
				saveLastSearch(&LastSearch{
					Command:        "flights",
					Origin:         strings.Join(origins, ","),
					Destination:    strings.Join(destinations, ","),
					DepartDate:     date,
					FlightPrice:    f.Price,
					FlightCurrency: f.Currency,
					FlightAirline:  airline,
					FlightStops:    f.Stops,
				})
			}

			if format == "json" {
				// JSON parity with the text path: attach best-effort
				// destination intelligence. The wrapper embeds *result, so
				// setting it once covers both the wrapped and bare branches.
				if result != nil {
					result.Destination = arrival()
				}
				if pricePos != nil || len(savings) > 0 {
					return models.FormatJSON(os.Stdout, struct {
						*models.FlightSearchResult
						PricePosition *pricesignal.Position   `json:"price_position,omitempty"`
						Savings       []counterfactual.Saving `json:"savings,omitempty"`
					}{result, pricePos, savings})
				}
				return models.FormatJSON(os.Stdout, result)
			}

			if err := printFlightsTable(cmd.Context(), strings.Join(origins, ","), strings.Join(destinations, ","), result, explain, opts.Party()); err != nil {
				return err
			}
			printPricePosition(os.Stdout, pricePos)
			printSavings(os.Stdout, savings, time.Now())
			if flights.FaresLate(result) {
				if err := printLateFares(cmd.Context(), result, origins[0], destinations[0], date, opts, prefs, cmd.Flags().Changed("max-price"), explain); err != nil {
					return err
				}
			}

			// Additive destination intelligence for the arrival city. destArg is
			// the user's typed destination (city or airport code); Nominatim
			// resolves either. Best-effort: nil prints nothing.
			printDestinationFooter(arrival(), arrivalDates)

			// Auto-trigger: run applicable hack detectors and print tips
			// below the flight results.
			maybeShowFlightHackTips(cmd.Context(), origins, destinations, date, returnDate, opts, result, flightRailFly)

			if openFlag && result.Success && len(result.Flights) > 0 && result.Flights[0].BookingURL != "" {
				_ = openBrowser(result.Flights[0].BookingURL)
			}
			return nil
		},
	}

	cmd.Flags().StringVar(&returnDate, "return", "", "Return date for round-trip (YYYY-MM-DD)")
	cmd.Flags().StringVar(&cabin, "cabin", "economy", "Cabin class: economy, premium_economy, business, first")
	cmd.Flags().StringVar(&maxStops, "stops", "any", "Max stops: any, nonstop, one_stop, two_plus")
	cmd.Flags().StringVar(&sortBy, "sort", "", "Sort by: cheapest, duration, departure, arrival")
	cmd.Flags().StringSliceVar(&airlines, "airline", nil, "Filter by airline IATA code (repeatable)")
	cmd.Flags().StringSliceVar(&alliances, "alliance", nil, "Only this alliance: STAR_ALLIANCE, ONEWORLD or SKYTEAM (repeatable)")
	cmd.Flags().StringSliceVar(&layoverAt, "layover-at", nil, "Restrict layovers to these airports")
	cmd.Flags().StringVar(&depart, "depart", "", "Departure time, e.g. 09:00-12:00, 09:00- or -12:00 (local time)")
	cmd.Flags().StringVar(&arrive, "arrive", "", "Landing time, written the same way")
	cmd.Flags().StringVar(&returnDepart, "return-depart", "", "Departure time of the return flight")
	cmd.Flags().StringVar(&returnArrive, "return-arrive", "", "Landing time of the return flight")
	cmd.Flags().IntVar(&maxDuration, "max-duration", 0, "Longest travel time in minutes, layovers included; each direction of a round trip on its own (0 = no limit)")
	cmd.Flags().IntVar(&adults, "adults", 1, "Number of adult passengers; prices are the total for all travellers")
	cmd.Flags().IntVar(&maxPrice, "max-price", 0, "Maximum flight price in whole units of the ranking currency (--currency; when not given, your display currency, EUR by default), compared with the total for all travellers; 0 = no limit. Overrides the saved profile budget cap when set.")
	cmd.Flags().StringVar(&format, "format", "table", "Output format: table, json")
	cmd.Flags().StringVar(&targetCurrency, "currency", "", "Currency every fare is converted to, compared and budgeted in (e.g. EUR, USD). Empty = your display currency (EUR by default)")
	cmd.Flags().BoolVar(&compareCabins, "compare-cabins", false, "Compare prices across all cabin classes (economy, premium, business, first)")
	cmd.Flags().BoolVar(&explain, "explain", false, "Show per-factor profile match breakdown for each result")
	cmd.Flags().BoolVar(&award, "award", false, "Search Flying Blue award availability instead of cash fares")
	cmd.Flags().StringVar(&awardCookies, "award-cookies", "", "KLM/Flying Blue Cookie header for --award (or set AFKL_KLM_COOKIES)")
	cmd.Flags().StringVar(&provider, "provider", "", "Flight provider, or a comma-separated list of providers (merged, each under its own timeout; not google/kiwi). Empty = default (Google Flights + Kiwi + Skiplagged merge), skiplagged = Skiplagged MCP only (hidden-city + virtual-interlining defaults), afklm = Air France-KLM Offers API only (opt-in, native round-trip fares; requires credential), ryanair|wizzair|transavia|easyjet|vueling|norwegian = a single low-cost carrier only (round-trips composed as two one-way tickets; transavia/easyjet/vueling/norwegian are opt-in and require a reachable endpoint)")
	cmd.Flags().DurationVar(&providerTO, "provider-timeout", 0, "Time budget per provider (e.g. 8s). 0 = TRVL_PROVIDER_TIMEOUT, else 20s")
	cmd.Flags().BoolVar(&flightRailFly, "rail-fly", false, "Expand the search to rail-connected origins (KL/AF Air&Rail), surfacing cheaper rail+fly bundles even when the origin is outside the default hub list")
	cmd.Flags().BoolVar(&deep, "deep", false, "Run a budget-gated counterfactual fan-out (nearby airports, split tickets, hidden city). Issues extra provider calls, capped by a best-effort budget that never delays the primary search")
	cmd.Flags().BoolVar(&noGeo, "no-geo", false, "Disable geo-IP origin detection (also honored via TRVL_NO_GEO=1). Origin then resolves only from an explicit code or your saved home airport.")
	cmd.Flags().BoolVar(&stealth, "stealth", false, "Opt in to authorized first-party stealth access (Chrome HTTP/2 fingerprint) for the flight fetch. Default off. Scope-fenced: activates ONLY for hosts on the operator allowlist TRVL_STEALTH_ALLOWLIST (comma-separated; empty = never). Fail-safe: a non-allowlisted host runs the normal path. Using stealth against sites that prohibit automated access is the operator's responsibility.")

	cmd.ValidArgsFunction = airportCompletion

	return cmd
}

// matchRouteDeals finds feed deals for a route; a test swaps it to stay offline.
var matchRouteDeals = deals.MatchDeals

// printDealFeed prints matched deals as what they are: feed items, not results
// of this search. Callers print it after the last section of their output.
func printDealFeed(matched []deals.Deal) {
	if len(matched) == 0 {
		return
	}
	fmt.Println()
	for _, d := range matched {
		fmt.Println(dealFeedLine(d))
	}
}

// dealFeedLine prints a matched deal as what it is: a feed item, not a result
// of this search. A source key with no display name prints as the key.
func dealFeedLine(d deals.Deal) string {
	name := deals.SourceNames[d.Source]
	if name == "" {
		name = d.Source
	}
	if name == "" {
		name = "unknown source"
	}
	return fmt.Sprintf("Deal feed (%s): %s (not part of the results above)", name, d.Title)
}

// allInCostIn is the shared all-in helper; a variable so a test can make the
// fee unconvertible without a network.
var allInCostIn = flights.AllInCostIn

// applyCurrencyFlags sets the options the --currency and --max-price flags
// name: the currency every fare is ranked, budgeted and shown in, and the
// ceiling, which is in that currency.
func applyCurrencyFlags(opts *flights.SearchOptions, currency string, maxPrice int) {
	opts.RankingCurrency = currency
	opts.MaxPrice = maxPrice
}

// printFlightsTable renders flight results as an ASCII table. Every fare in
// result.Flights is already in the ranking currency (the search converts them);
// fares that could not be converted are listed apart under the table.
func printFlightsTable(ctx context.Context, origin, destination string, result *models.FlightSearchResult, explain bool, party int) error {
	if !result.Success {
		_, _ = fmt.Fprintf(os.Stderr, "Search failed: %s\n", result.Error)
		return nil
	}

	if result.Count == 0 {
		if len(result.UnrankedFares) > 0 {
			plural := "s"
			if len(result.UnrankedFares) == 1 {
				plural = ""
			}
			fmt.Printf("No fare could be ranked: %d fare%s listed apart (no currency, or no exchange rate to the ranking currency).\n", len(result.UnrankedFares), plural)
		} else {
			fmt.Println(flightsEmptyMessage(result))
		}
		// A price limit that alone left nothing: say what is above it.
		if result.BudgetNote != "" {
			fmt.Println(result.BudgetNote + ".")
		}
		if result.CurrencyNote != "" {
			fmt.Println(result.CurrencyNote + ".")
		}
		// An empty answer under filters a source could not apply is not a
		// "no flights" for the search asked (MIK-11488).
		if notes := models.ProviderNoteLines(result.ProviderStatuses); notes != "" {
			fmt.Println(notes)
		}
		if age := models.FareAgeLines(result.ProviderStatuses, time.Now(), time.Local); age != "" {
			fmt.Println(age)
		}
		printMatrixNote(os.Stdout, result)
		printUnrankedFares(result.UnrankedFares, result.UnrankedOmitted)
		return nil
	}

	// The banner describes the rows that came back, nothing else. Matched deals
	// from the RSS and Explore feeds are other searches: they print as labelled
	// lines below the table (MIK-11342).
	bannerLines := []string{fmt.Sprintf("Found %d flights", result.Count)}
	matchedDeals := matchRouteDeals(ctx, origin, destination)
	models.Banner(os.Stdout, "✈️", fmt.Sprintf("Flights · %s", result.TripType), bannerLines...)
	fmt.Println()
	printPartyNote(party)
	// Some providers failed: say so above the table, so the list and the
	// cheapest line below are not read as the whole market (MIK-8088).
	partialNote := models.PartialCoverageNote(result.ProviderStatuses)
	printPartialNote(partialNote)
	if result.CurrencyNote != "" {
		fmt.Println(result.CurrencyNote + ".")
		fmt.Println()
	}
	// Stated limits (MIK-11488): filters a source could not apply, and the
	// native Google round-trip fare the results page cannot give.
	if notes := models.ProviderNoteLines(result.ProviderStatuses); notes != "" {
		fmt.Println(notes)
		fmt.Println()
	}
	if age := models.FareAgeLines(result.ProviderStatuses, time.Now(), time.Local); age != "" {
		fmt.Println(age)
		fmt.Println()
	}
	printMatrixNote(os.Stdout, result)

	showProvider := false
	showNotes := false
	for _, f := range result.Flights {
		if f.Provider != "" && !strings.EqualFold(f.Provider, "google_flights") {
			showProvider = true
		}
		if flightWarnings(f) != "" {
			showNotes = true
		}
	}

	// Compute all-in costs (base fare + baggage fees - FF benefits).
	// Only shown when at least one flight's all-in cost differs from base.
	type allInInfo struct {
		cost        float64
		breakdown   string
		unavailable bool // the fee has no exchange rate into the fare's currency
	}
	allInData := make([]allInInfo, len(result.Flights))
	showAllIn := false
	prefs, _ := preferences.Load() //nolint:errcheck // default prefs on error
	if prefs != nil {              // all-in is self-gating: column only appears when allIn != basePrice for any flight
		needCheckedBag := !prefs.CarryOnOnly
		needCarryOn := true
		var ffStatuses []baggage.FFStatus
		for _, fp := range prefs.FrequentFlyerPrograms {
			ffStatuses = append(ffStatuses, baggage.FFStatus{
				Alliance: fp.Alliance,
				Tier:     fp.Tier,
			})
		}
		for i, f := range result.Flights {
			airlineCode := ""
			if len(f.Legs) > 0 {
				airlineCode = f.Legs[0].AirlineCode
			}
			if airlineCode == "" {
				continue
			}
			allIn, breakdown, ok := allInCostIn(ctx, f.Price, f.Currency, airlineCode, flights.BagsOf(f), needCheckedBag, needCarryOn, ffStatuses, party)
			if !ok {
				allInData[i] = allInInfo{unavailable: true}
				showAllIn = true
				continue
			}
			allInData[i] = allInInfo{cost: allIn, breakdown: breakdown}
			if allIn != f.Price {
				showAllIn = true
			}
		}
	}

	headers := []string{"#", "Price"}
	if showAllIn {
		headers = append(headers, "All-in")
	}
	headers = append(headers, "Duration", "Stops", "Route")
	if showProvider {
		headers = append(headers, "Provider")
	}
	headers = append(headers, "Airline", "Flight", "Aircraft", "Departs", "Arrives")
	if showNotes {
		headers = append(headers, "Notes")
	}
	var rows [][]string
	var prices priceScale

	for _, f := range result.Flights {
		prices = prices.With(f.Price)
	}

	for i, f := range result.Flights {
		route := flightRoute(f)
		airline := flightAirlinesDisplay(f)
		flightNum := flightNumbersDisplay(f)
		aircraft := flightAircraftDisplay(f)
		departs := ""
		arrives := ""

		if len(f.Legs) > 0 {
			departs = formatLegDeparture(f.Legs[0].DepartureTime)
			arrives = formatLegArrival(f.Legs[0].DepartureTime, f.Legs[len(f.Legs)-1].ArrivalTime)
		}

		row := []string{
			fmt.Sprintf("%d", i+1),
			prices.Apply(f.Price, convertedPriceCell(f)),
		}
		if showAllIn {
			if allInData[i].unavailable {
				row = append(row, "n/a")
			} else {
				row = append(row, formatAllIn(f.Price, f.Currency, allInData[i].cost, allInData[i].breakdown))
			}
		}
		row = append(row,
			formatDuration(f.Duration),
			colorizeStops(f.Stops),
			route,
		)
		if showProvider {
			row = append(row, flightProviderLabel(f))
		}
		row = append(row, airline, flightNum, aircraft, departs, arrives)
		if showNotes {
			row = append(row, flightWarnings(f))
		}
		rows = append(rows, row)
	}

	models.FormatTable(os.Stdout, headers, rows)

	// Direct booking links, numbered to match the table's "#" column, so every
	// option shown is directly actionable. Full URLs would shatter table
	// alignment, so they live in a list beneath the grid.
	printBookingLinks(os.Stdout, result.Flights)

	// Summary: cheapest flight, picked among the fares that have a price
	// (the unranked fares are not in result.Flights at all).
	if cheapestAt := models.CheapestPriced(result.Flights); cheapestAt >= 0 {
		cheapest := result.Flights[cheapestAt]
		airline := ""
		if len(cheapest.Legs) > 0 {
			airline = cheapest.Legs[0].Airline
		}
		descriptorParts := []string{}
		if provider := flightProviderLabel(cheapest); provider != "" && (!strings.EqualFold(cheapest.Provider, "google_flights") || airline == "") {
			descriptorParts = append(descriptorParts, provider)
		}
		if airline != "" {
			descriptorParts = append(descriptorParts, airline)
		}
		if cheapest.SelfConnect {
			descriptorParts = append(descriptorParts, "self-connect")
		}
		descriptor := strings.Join(descriptorParts, ", ")
		if descriptor == "" {
			descriptor = "-"
		}
		label := "Cheapest"
		if partialNote != "" {
			label = "Cheapest found"
		}
		models.Summary(os.Stdout, fmt.Sprintf("%s: %s %.0f (%s, %s)",
			label, cheapest.Currency, cheapest.Price, descriptor, formatStops(cheapest.Stops)))
		models.BookingHint(os.Stdout)

		// Miles earning estimate for users with FF programmes.
		if prefs != nil {
			printMilesEarning(prefs, origin, destination, cheapest)
		}
	}

	// Fares that could not be put in the ranking currency: shown apart, never
	// in the table, never the cheapest line.
	printUnrankedFares(result.UnrankedFares, result.UnrankedOmitted)

	// Deal-feed matches (cached, non-blocking), kept apart from the results.
	printDealFeed(matchedDeals)

	// --explain: per-flight profile match breakdown.
	if explain {
		fmt.Println()
		// Determine primary destination IATA for scoring (first element if multi-airport).
		destCode := destination
		if idx := strings.Index(destination, ","); idx >= 0 {
			destCode = destination[:idx]
		}
		for i, f := range result.Flights {
			matchScore, breakdown := scoring.ComputeProfileMatch(prefs, scoring.DiscoverInput{
				AirportCode:  destCode,
				FlightPrice:  f.Price,
				Total:        f.Price,
				Stops:        f.Stops,
				DepartTime:   flightDepartHHMM(f),
				ArrivalTime:  flightArrivalHHMM(f),
				AirlineCodes: flightAirlineCodes(f),
			})
			label := fmt.Sprintf("#%d", i+1)
			if len(f.Legs) > 0 && f.Legs[0].Airline != "" {
				label = fmt.Sprintf("#%d %s", i+1, f.Legs[0].Airline)
			}
			printMatchBreakdown(label, matchScore, breakdown)
		}
	}

	return nil
}

// flightSearchError adds each failed provider and its reason to a failed
// search's error, so a blocked provider is distinguishable from an outage
// (MIK-7989). The search returns its provider statuses alongside the error.
func flightSearchError(result *models.FlightSearchResult, err error) error {
	if result == nil {
		return err
	}
	if lines := models.ProviderFailureLines(result.ProviderStatuses); lines != "" {
		return fmt.Errorf("%w\n%s", err, lines)
	}
	return err
}

// flightsEmptyMessage says "No flights found." only when every provider
// answered; otherwise it reports partial coverage and the failed providers
// (MIK-8041).
func flightsEmptyMessage(result *models.FlightSearchResult) string {
	if result.Completeness.MayClaimExhaustive() {
		return "No flights found."
	}
	return "No flights returned. " + result.Completeness.IncompleteNote() + "\n" + models.ProviderFailureLines(result.ProviderStatuses)
}

// reportFlightFailure returns the error for a failed search. With
// --format json it first prints the result, so a script still gets
// provider_statuses (each with its reason) when every provider failed
// (MIK-8032).
func reportFlightFailure(w io.Writer, format string, result *models.FlightSearchResult, err error) error {
	searchErr := flightSearchError(result, err)
	if format == "json" && result != nil {
		if writeErr := models.FormatJSON(w, result); writeErr != nil {
			return errors.Join(searchErr, fmt.Errorf("write JSON: %w", writeErr))
		}
		// The result is on stdout: no second, generic JSON object after it.
		return afterOwnJSON(searchErr)
	} else if format != "json" {
		// The terminal gets the Matrix link under the same rule as a search
		// that returned rows: only beside a Google row without fares.
		printMatrixNote(w, result)
	}
	return searchErr
}

// printMatrixNote prints the ITA Matrix link on the terminal, only where trvl
// already prints a browser link: the Google Flights row that got no fares. It
// reads the link from the result when it prints, so the stored hint (which
// JSON and MCP carry too) never holds the sentence.
func printMatrixNote(w io.Writer, result *models.FlightSearchResult) {
	if result == nil || result.MatrixURL == "" {
		return
	}
	for _, st := range result.ProviderStatuses {
		if st.FixHintCode == models.FixHintGoogleRetryLink {
			_, _ = fmt.Fprintf(w, "%s\n%s\n\n", result.MatrixNote, result.MatrixURL)
			return
		}
	}
}

// soloFailureResult gives a failed search a result to report. The
// single-provider searches return no result on error, which left
// --format json empty; their error becomes that provider's status
// (MIK-8041). An existing result is returned unchanged.
func soloFailureResult(result *models.FlightSearchResult, provider string, err error) *models.FlightSearchResult {
	if result != nil {
		return result
	}
	id := strings.ToLower(strings.TrimSpace(provider))
	if id == "" {
		id = "flights"
	}
	return &models.FlightSearchResult{
		Error: err.Error(),
		ProviderStatuses: []models.ProviderStatus{{
			ID:     id,
			Name:   id,
			Status: models.ClassifyProviderError(err),
			Error:  err.Error(),
		}},
	}
}

// searchPriceFeed logs a single-route search into price history and returns
// its price signals. ok is false when the search spans several airports (its
// cheapest fare has no one route to be filed under) or found nothing.
// returnDate keeps a round trip in its own series (MIK-10963).
func searchPriceFeed(origins, destinations []string, date, returnDate string, adults int, result *models.FlightSearchResult, now time.Time) (pricefeed.FlightResult, bool) {
	if len(origins) != 1 || len(destinations) != 1 || result == nil || len(result.Flights) == 0 {
		return pricefeed.FlightResult{}, false
	}
	return pricefeed.Flight(origins[0], destinations[0], date, returnDate, adults, result, now), true
}
