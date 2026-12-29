// Package main -- find.go
//
// `trvl find` — the primary user-facing trip search command. Profile-driven,
// applies the whole search pipeline with sensible defaults so a single
// `trvl find PRG` expands origin from preferences, fans out to rail+fly and
// nearby airports, filters on lounge access + no-early-connection, ranks by
// price, and returns the top bundles.
//
// Relationship to other commands:
//   - `trvl flights`: low-level, flag-rich. Use when you want precise control.
//   - `trvl search`: natural-language entry point.
//   - `trvl find`:   profile-aware, opinionated defaults, minimum typing.
//
// Back-compat: `trvl hunt` is retained as a hidden alias of `trvl find`.
//
// Reference: ~/.claude/data/travel_search_mental_model.md section "TRVL
// IMPROVEMENT PROPOSAL".
package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/MikkoParkkola/trvl/internal/calendarbusy"
	"github.com/MikkoParkkola/trvl/internal/flights"
	"github.com/MikkoParkkola/trvl/internal/lounges"
	"github.com/MikkoParkkola/trvl/internal/models"
	"github.com/MikkoParkkola/trvl/internal/preferences"
	"github.com/MikkoParkkola/trvl/internal/tripsearch"
	"github.com/spf13/cobra"
)

// findCmd returns the primary `trvl find` command (the orchestrated
// search). findCmdWith takes a cobra Use template so both `find` and the
// hidden `hunt` alias can share the implementation.
func findCmd() *cobra.Command {
	return findCmdWith("find DESTINATION | find ORIGIN DESTINATION [DATE]", false)
}

// huntCmd returns the hidden back-compat alias `trvl hunt`. Delegates to
// findCmd's implementation so behavior stays identical.
func huntCmd() *cobra.Command {
	return findCmdWith("hunt DESTINATION | hunt ORIGIN DESTINATION [DATE]", true)
}

func findCmdWith(use string, hidden bool) *cobra.Command {
	var (
		returnDate      string
		cabin           string
		format          string
		minLayoverStr   string
		layoverAirports []string
		noEarlyConn     bool
		loungeRequired  bool
		hiddenCity      bool
		topN            int
		calendarInsert  bool
		withinDays      int
		relax           []string
		returnNights    int
		noCalendar      bool
	)

	cmd := &cobra.Command{
		Use:    use,
		Hidden: hidden,
		// Two arguments are ORIGIN and DESTINATION; a date only ever comes third.
		Annotations: map[string]string{dateLayoutAnnotation: "3:2"},
		Short:       "Find the best flights for a trip, checked against your preferences",
		Long: `Search flights the way a careful traveller would, in seven steps:

1. Multi-airport origin spread (home + nearby from preferences)
2. RT via primary airline (google_flights)
3. Rail+fly origins (ZWE/ZYR) when AMS involved
4. Hidden-city skip-last-leg detection (optional)
5. Post-search filters (time, lounge, no-early-connection)
6. Rank: cheapest profile-compliant first
7. Top N bundles presented

ORIGIN defaults to "home" (expanded from preferences.home_airports).
DATE defaults to the next Saturday at least 14 days out.
With a single argument (destination only) trvl picks both for you.

Example:
  trvl find PRG                                     # origin=home, date=next Saturday 14d+
  trvl find AMS PRG                                 # origin explicit, date inferred
  trvl find home PRG 2026-04-23 --return 2026-06-03 # all three args`,
		Args: cobra.RangeArgs(1, 3),
		RunE: func(cmd *cobra.Command, args []string) error {
			if _, err := time.Parse("2006-01-02", returnDate); returnDate != "" && err != nil {
				return fmt.Errorf("--return %q is not a YYYY-MM-DD date", returnDate)
			}
			origin, dest, date, dateSource := inferFindArgsSmart(cmd.Context(), args, noCalendar)
			req := tripsearch.Request{
				Origin:            origin,
				Destination:       dest,
				Date:              date,
				ReturnDate:        computeReturnDate(returnDate, date, returnNights),
				Cabin:             cabin,
				MinLayoverMinutes: tripsearch.ParseDuration(minLayoverStr),
				LayoverAirports:   layoverAirports,
				NoEarlyConnection: noEarlyConn,
				LoungeRequired:    loungeRequired,
				HiddenCity:        hiddenCity,
				TopN:              topN,
			}
			if !cmd.Flags().Changed("lounge-required") {
				req.LoungeRequired = holdsPriorityPass()
			}
			applyRelax(&req, relax)
			if withinDays > 0 {
				// The sweep moves a --return-nights return with each date;
				// an explicit --return stays as given.
				nights := returnNights
				if returnDate != "" {
					nights = 0
				}
				return runFindSweep(cmd.Context(), req, format, withinDays, nights)
			}
			return runFindWithSource(cmd.Context(), req, format, calendarInsert, len(args), dateSource)
		},
	}

	cmd.Flags().StringVar(&returnDate, "return", "", "Return date (YYYY-MM-DD)")
	cmd.Flags().StringVar(&cabin, "cabin", "economy", "Cabin class")
	cmd.Flags().StringVar(&format, "format", "table", "Output format: table, json")
	cmd.Flags().StringVar(&minLayoverStr, "min-layover", "", "Minimum layover duration (e.g. 12h)")
	cmd.Flags().StringSliceVar(&layoverAirports, "layover-at", nil, "Restrict layovers to these airports")
	cmd.Flags().BoolVar(&noEarlyConn, "no-early-connection", true, "After overnight layover, require next departure at or after preferences.early_connection_floor (default 10:00) — the 'unhurried wake + breakfast' rule")
	cmd.Flags().BoolVar(&noEarlyConn, "no-aamuyo", true, "Deprecated alias for --no-early-connection")
	_ = cmd.Flags().MarkHidden("no-aamuyo")
	cmd.Flags().BoolVar(&loungeRequired, "lounge-required", false, "Drop flights that stop where Priority Pass lists no lounge; stops that could not be checked are kept and named. On by itself when your saved lounge cards include Priority Pass")
	cmd.Flags().BoolVar(&hiddenCity, "hidden-city", false, "Also detect hidden-city candidates")
	cmd.Flags().IntVar(&topN, "top", 3, "Number of top bundles to present")
	cmd.Flags().BoolVar(&calendarInsert, "calendar", false, "Insert chosen bundle (top 1) into Google Calendar via gws CLI")
	cmd.Flags().IntVar(&withinDays, "within", 0, "Sweep every Saturday in the next N days (starting from the default 14-day buffer) and merge bundles across all dates. 0 = single-date search using DATE only.")
	cmd.Flags().StringSliceVar(&relax, "relax", nil, "Pre-disable one or more filters before searching. Values: lounge, no-early-connection, layover. Example: --relax lounge,no-early-connection")
	cmd.Flags().IntVar(&returnNights, "return-nights", 0, "Auto-compute return date as DATE + N nights. 0 = one-way (or use --return for an explicit return).")
	cmd.Flags().BoolVar(&noCalendar, "no-calendar", false, "Skip Google Calendar / icalBuddy busy-interval lookup when auto-inferring the departure date.")

	return cmd
}

// runFind orchestrates one CLI invocation — calls internal/find, prints
// the inferred-defaults banner when the caller omitted positional args,
// and presents the result in the requested format.
//
// argCount is how many positional args the user actually supplied. Used
// only to decide whether to surface the "filled in defaults" banner.
func runFind(ctx context.Context, req tripsearch.Request, format string, calendarInsert bool, argCount int) error {
	if format != "json" && argCount < 3 {
		if argCount < 2 {
			fmt.Printf("Inferred origin=%s  date=%s (override with positional args)\n\n",
				req.Origin, req.Date)
		} else {
			fmt.Printf("Inferred date=%s (override with a third positional arg)\n\n",
				req.Date)
		}
	}

	result, err := tripsearch.Search(ctx, req, findSearch, nil)
	if err != nil {
		return err
	}

	// When the user did not supply an explicit origin (argCount < 2) and the
	// search returned results, record the winning bundle's departure airport so
	// future searches progressively include high-affinity origins in home-fan
	// expansion. Non-fatal — a write failure never blocks search output.
	if argCount < 2 && len(result.Flights) > 0 && len(result.Flights[0].Legs) > 0 {
		winner := result.Flights[0].Legs[0].DepartureAirport.Code
		if winner != "" {
			if rerr := preferences.RecordWinningOrigin(winner); rerr != nil {
				_, _ = fmt.Fprintf(os.Stderr, "affinity update skipped: %v\n", rerr)
			}
		}
	}

	loungeNote := tripsearch.LoungeNote(result.FiltersApplied.LoungeAccess.Unchecked)
	if format == "json" {
		// Reassemble the classic FlightSearchResult shape so downstream
		// tooling and tests consuming the old schema keep working.
		fsr := &models.FlightSearchResult{
			Success:          true,
			TripType:         result.TripType,
			Flights:          result.Flights,
			Count:            result.Count,
			ProviderStatuses: result.ProviderStatuses,
			Completeness:     result.Completeness,
			UnrankedFares:    result.UnrankedFares,
			UnrankedOmitted:  result.UnrankedOmitted,
			LoungeNote:       loungeNote,
		}
		return models.FormatJSON(os.Stdout, fsr)
	}

	printPartialNote(result.PartialNote())
	printLoungeNote(loungeNote)
	defer printUnrankedFares(result.UnrankedFares, result.UnrankedOmitted) // below the table or the no-results line
	if len(result.Flights) == 0 {
		fmt.Println("No profile-compliant flights found. Loosen filters or extend search window.")
		if result.PreFilterCount > 0 {
			fmt.Printf("(Pre-filter count: %d → 0 after %s)\n",
				result.PreFilterCount, filterSummary(result.FiltersApplied))
		}
		return nil
	}

	fmt.Printf("trvl find: top %d bundles\n\n", len(result.Flights))
	for i, f := range result.Flights {
		hacks := tripsearch.Annotations(f, result.Origins)
		savings := ""
		if baseline := baselineDirectPrice(result.Flights, f.Currency); baseline > 0 && f.Price > 0 && f.Price < baseline && hacks != "" {
			savings = fmt.Sprintf("  [saves %s vs direct]", bundleAmount(f.Currency, baseline-f.Price, true))
		}
		fmt.Printf("%d. %s  %s  %s%s\n", i+1, bundleAmount(f.Currency, f.Price, true), tripsearch.RouteSummary(f), hacks, savings)
	}

	if calendarInsert && len(result.Flights) > 0 {
		if err := insertBundleCalendar(result.Flights[0]); err != nil {
			_, _ = fmt.Fprintf(os.Stderr, "calendar insert failed: %v\n", err)
		}
	}

	return nil
}

// printLoungeNote prints which airports' lounges went unchecked, if any.
func printLoungeNote(note string) {
	if note != "" {
		fmt.Printf("%s\n\n", note)
	}
}

// filterSummary renders which filters dropped how many flights. Used in the
// "no results" explainer so the user knows which knob to loosen.
func filterSummary(log tripsearch.FilterLog) string {
	parts := []string{}
	if log.LongLayover.Ran {
		parts = append(parts, fmt.Sprintf("long-layover=-%d", log.LongLayover.Dropped))
	}
	if log.LoungeAccess.Ran {
		parts = append(parts, fmt.Sprintf("lounge=-%d", log.LoungeAccess.Dropped))
	}
	if log.NoEarlyConnection.Ran {
		parts = append(parts, fmt.Sprintf("no-early-connection=-%d", log.NoEarlyConnection.Dropped))
	}
	if len(parts) == 0 {
		return "no filters"
	}
	out := parts[0]
	for _, p := range parts[1:] {
		out += ", " + p
	}
	return out
}

// insertBundleCalendar shells out to `gws calendar insert` for the flight.
// Non-fatal on failure — printed to stderr.
func insertBundleCalendar(f models.FlightResult) error {
	title, start, end, desc, err := tripsearch.CalendarEventForBundle(f)
	if err != nil {
		return err
	}
	// #nosec G204 -- fixed gws executable; event values are separate argv and
	// never interpreted by a shell.
	cmd := exec.Command("gws", "calendar", "insert",
		"--summary", title,
		"--start", start,
		"--end", end,
		"--description", desc,
	)
	cmd.Stderr = os.Stderr
	return cmd.Run()
}

// inferFindArgs maps positional args to (origin, destination, date) using
// profile-first defaults: origin defaults to "home", date defaults to the
// next Saturday at least 14 days out. Destination is always required.
//
// Call shapes:
//
//	1 arg : [dest]               origin=home, date=autoDate
//	2 args: [origin, dest]       date=autoDate
//	3 args: [origin, dest, date] as-is (classic shape)
func inferFindArgs(args []string) (origin, destination, date string) {
	switch len(args) {
	case 1:
		return "home", args[0], nextSaturdayISO(time.Now())
	case 2:
		return args[0], args[1], nextSaturdayISO(time.Now())
	default:
		return args[0], args[1], args[2]
	}
}

// nextSaturdayISO returns the next Saturday that is at least 14 days after
// `from`, formatted as an ISO 8601 date. The 14-day buffer avoids last-
// minute pricing and leaves time for rail+fly logistics.
func nextSaturdayISO(from time.Time) string {
	target := from.AddDate(0, 0, 14)
	// time.Saturday == 6
	offset := (int(time.Saturday) - int(target.Weekday()) + 7) % 7
	target = target.AddDate(0, 0, offset)
	return target.Format("2006-01-02")
}

// bundleAmount writes a bundle's price in the currency it is in: "USD 108", or
// "€108" for euro when euroSign is set (the one-date table's long-standing
// form); the bare number when the fare names no currency; "unpriced" when it
// has no price, so no unknown fare reads as free.
func bundleAmount(currency string, amount float64, euroSign bool) string {
	switch {
	case amount <= 0:
		return "unpriced"
	case currency == "":
		return fmt.Sprintf("%.0f", amount)
	case euroSign && strings.EqualFold(currency, "EUR"):
		return fmt.Sprintf("€%.0f", amount)
	}
	return formatPrice(amount, strings.ToUpper(currency))
}

// baselineDirectPrice returns the cheapest priced fare in the given currency
// among bundles whose first leg is not a rail-fly origin (ZWE/ZYR); 0 when none
// (or no currency), and callers then show no saving.
func baselineDirectPrice(fls []models.FlightResult, currency string) float64 {
	railFly := map[string]bool{"ZWE": true, "ZYR": true}
	best := 0.0
	for _, f := range fls {
		if len(f.Legs) == 0 || f.Price <= 0 || currency == "" || !strings.EqualFold(f.Currency, currency) {
			continue
		}
		if railFly[f.Legs[0].DepartureAirport.Code] {
			continue
		}
		if best == 0 || f.Price < best {
			best = f.Price
		}
	}
	return best
}

// holdsPriorityPass reports whether the saved lounge cards include one.
func holdsPriorityPass() bool {
	prefs, _ := preferences.Load()
	return prefs != nil && slices.ContainsFunc(prefs.LoungeCards, lounges.IsPriorityPass)
}

// applyRelax pre-disables filters listed in the --relax flag. Filter names
// that are not recognised are silently skipped so a typo never blocks a
// search — the user can rerun with a corrected value.
func applyRelax(req *tripsearch.Request, relax []string) {
	for _, r := range relax {
		switch r {
		case "lounge", "lounge-required":
			req.LoungeRequired = false
		case "no-early-connection", "early-connection":
			req.NoEarlyConnection = false
		case "layover", "long-layover":
			req.MinLayoverMinutes = 0
			req.LayoverAirports = nil
		}
	}
}

// findSearch is the flight search behind trvl find; nil means the live
// tripsearch.DefaultSearch. Tests swap in a fake.
var findSearch tripsearch.SearchFunc

// runFindSweep iterates over the next N Saturdays starting from req.Date,
// runs tripsearch.Search for each, merges the bundles, re-ranks by price,
// and presents the combined top-N. Capped at 4 probes to avoid runaway
// fan-out on slow scrapers. With returnNights > 0 each date returns that many
// nights later; otherwise base.ReturnDate stays fixed, and a date departing
// after it is named and not searched.
func runFindSweep(ctx context.Context, base tripsearch.Request, format string, withinDays, returnNights int) error {
	dates := sweepSaturdays(base.Date, withinDays, 4)
	if format != "json" {
		fmt.Printf("Sweeping %d dates: %s\n\n", len(dates), strings.Join(dates, ", "))
	}

	merged := &tripsearch.Result{}
	skipped := 0 // dates left out because they depart after the return
	topN := base.TopN
	if topN == 0 {
		topN = 3
	}
	// A sweep asks Google no page on any day: one page per day cannot be sent
	// safely (MIK-11488 RT.7); the other providers price every day.
	sweepCtx := flights.WithoutGooglePage(ctx)
	var unchecked []string // airports the lounge filter got no answer for
	for _, d := range dates {
		req := base
		req.Date = d
		if returnNights > 0 {
			req.ReturnDate = computeReturnDate("", d, returnNights)
		} else if req.ReturnDate != "" && d > req.ReturnDate { // ISO dates order as strings
			why := "departs after the return date " + req.ReturnDate
			if format != "json" {
				fmt.Printf("%s left out: it %s\n", d, why)
			}
			merged.ProviderStatuses = append(merged.ProviderStatuses, tripsearch.LabelStatusesWithDate(
				[]models.ProviderStatus{{ID: "search", Name: "Search", Status: models.StatusSkipped, Error: why}}, d)...)
			skipped++
			continue
		}
		res, err := tripsearch.Search(sweepCtx, req, findSearch, nil)
		if err != nil || res == nil {
			// A failed date still says which providers failed.
			var serr *tripsearch.SearchError
			if errors.As(err, &serr) && len(serr.ProviderStatuses) > 0 {
				merged.ProviderStatuses = append(merged.ProviderStatuses, tripsearch.LabelStatusesWithDate(serr.ProviderStatuses, d)...)
				continue
			}
			// No provider evidence (e.g. preferences failed to load): the date
			// itself is the failure, so the sweep cannot claim full coverage.
			msg := "no result"
			if err != nil {
				msg = err.Error()
			}
			merged.ProviderStatuses = append(merged.ProviderStatuses, tripsearch.LabelStatusesWithDate(
				[]models.ProviderStatus{{ID: "search", Name: "Search", Status: models.StatusError, Error: msg}}, d)...)
			continue
		}
		merged.ProviderStatuses = append(merged.ProviderStatuses, tripsearch.LabelStatusesWithDate(res.ProviderStatuses, d)...)
		merged.Flights = append(merged.Flights, res.Flights...)
		merged.UnrankedFares = append(merged.UnrankedFares, res.UnrankedFares...)
		merged.UnrankedOmitted += res.UnrankedOmitted
		merged.Origins = res.Origins
		merged.TripType = res.TripType
		merged.PreFilterCount += res.PreFilterCount
		unchecked = append(unchecked, res.FiltersApplied.LoungeAccess.Unchecked...)
	}
	if skipped > 0 && skipped == len(dates) {
		msg := "No date searched: every swept date departs after the return date " + base.ReturnDate
		if format == "json" {
			return models.FormatJSON(os.Stdout, &models.FlightSearchResult{Success: false, Error: msg, ProviderStatuses: merged.ProviderStatuses})
		}
		fmt.Println(msg)
		return nil
	}
	// Rank in one currency, the one every date's search ranks in: a bundle in
	// any other has no rate to it, so it is kept apart, never ranked.
	cur := flights.RankingCurrency(flights.SearchOptions{})
	var ranked []models.FlightResult
	apart := merged.UnrankedFares
	for _, f := range merged.Flights {
		if strings.EqualFold(f.Currency, cur) {
			ranked = append(ranked, f)
		} else {
			apart = append(apart, f)
		}
	}
	merged.Flights = ranked
	sort.SliceStable(merged.Flights, func(i, j int) bool { return tripsearch.RanksBefore(merged.Flights[i], merged.Flights[j]) })
	if len(merged.Flights) > topN {
		merged.Flights = merged.Flights[:topN]
	}
	merged.Count = len(merged.Flights)
	merged.Completeness = models.ComputeCompleteness(merged.ProviderStatuses)

	if format == "json" {
		return models.FormatJSON(os.Stdout, &models.FlightSearchResult{
			Success: true, TripType: merged.TripType,
			Flights: merged.Flights, Count: merged.Count,
			ProviderStatuses: merged.ProviderStatuses, Completeness: merged.Completeness,
			UnrankedFares: apart, UnrankedOmitted: merged.UnrankedOmitted,
			LoungeNote: tripsearch.LoungeNote(unchecked),
		})
	}
	// The fares left out of the ranking are shown below the table, or below the
	// no-results line.
	defer printUnrankedFares(apart, merged.UnrankedOmitted)
	if note := merged.PartialNote(); note != "" {
		printPartialNote(fmt.Sprintf("counts are provider checks across %d dates. %s", len(dates), note))
	}
	printLoungeNote(tripsearch.LoungeNote(unchecked))
	if merged.Count == 0 {
		fmt.Println("Swept 0 profile-compliant bundles across all dates.")
		return nil
	}
	fmt.Printf("trvl find --within %dd: top %d bundles across %d dates\n\n",
		withinDays, merged.Count, len(dates))
	for i, f := range merged.Flights {
		hacks := tripsearch.Annotations(f, merged.Origins)
		dep := ""
		if len(f.Legs) > 0 {
			dep = f.Legs[0].DepartureTime
		}
		savings := ""
		if baseline := baselineDirectPrice(merged.Flights, f.Currency); baseline > 0 && f.Price > 0 && f.Price < baseline && hacks != "" {
			savings = fmt.Sprintf("  [saves %s vs direct]", bundleAmount(f.Currency, baseline-f.Price, false))
		}
		fmt.Printf("%d. %s  %s  %s  %s%s\n",
			i+1, bundleAmount(f.Currency, f.Price, false), dep, tripsearch.RouteSummary(f), hacks, savings)
	}
	return nil
}

// sweepSaturdays returns up to `cap` Saturdays starting from fromISO and
// extending windowDays days forward. When fromISO is already a Saturday it
// is included; otherwise the sweep snaps to the first Saturday at or after
// fromISO. Safety cap prevents runaway fan-out on slow scrapers.
func sweepSaturdays(fromISO string, windowDays, cap int) []string {
	start, err := time.Parse("2006-01-02", fromISO)
	if err != nil {
		return []string{fromISO}
	}
	offset := (int(time.Saturday) - int(start.Weekday()) + 7) % 7
	cur := start.AddDate(0, 0, offset)
	end := start.AddDate(0, 0, windowDays)
	var out []string
	for !cur.After(end) && len(out) < cap {
		out = append(out, cur.Format("2006-01-02"))
		cur = cur.AddDate(0, 0, 7)
	}
	if len(out) == 0 {
		out = append(out, fromISO)
	}
	return out
}

// inferFindArgsSmart is the calendar-aware variant of inferFindArgs. Behaves
// identically when calendar lookup is disabled or fails; otherwise skips
// Saturdays that overlap busy intervals (from gws/icalBuddy) when the user
// did not supply a date explicitly.
//
// The returned `source` string is one of:
//
//	"explicit"       — user supplied DATE positional arg
//	"default-sat-14" — plain rule-based default (no calendar)
//	"calendar-free"  — skipped one or more busy Saturdays
//
// This lets the runFind presenter explain WHY a date was picked.
func inferFindArgsSmart(ctx context.Context, args []string, noCalendar bool) (origin, destination, date, source string) {
	switch len(args) {
	case 3:
		return args[0], args[1], args[2], "explicit"
	case 2:
		origin, destination = args[0], args[1]
	default:
		origin, destination = "home", args[0]
	}
	if noCalendar {
		return origin, destination, nextSaturdayISO(time.Now()), "default-sat-14"
	}
	// Best-effort calendar lookup — bounded 3s so a slow CLI never stalls.
	calCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	busy, _ := calendarbusy.Query(calCtx, 90)
	if len(busy) == 0 {
		return origin, destination, nextSaturdayISO(time.Now()), "default-sat-14"
	}
	free := calendarbusy.NextFreeSaturday(time.Now(), 14, 90, busy)
	return origin, destination, free, "calendar-free"
}

// computeReturnDate returns the return-date to send to the search provider.
// Explicit --return wins. Otherwise, when --return-nights N is supplied and
// the outbound date parses, returns outbound+N (ISO 8601). Empty means
// "one-way" — preserves legacy default.
func computeReturnDate(explicit, outbound string, nights int) string {
	if explicit != "" {
		return explicit
	}
	if nights <= 0 {
		return ""
	}
	t, err := time.Parse("2006-01-02", outbound)
	if err != nil {
		return ""
	}
	return t.AddDate(0, 0, nights).Format("2006-01-02")
}

// runFindWithSource wraps runFind with a richer banner that explains the
// date choice. Forwards everything else verbatim.
func runFindWithSource(ctx context.Context, req tripsearch.Request, format string, calendarInsert bool, argCount int, dateSource string) error {
	if format != "json" && dateSource == "calendar-free" {
		fmt.Printf("(date picked by calendar-aware search: first Saturday >= 14d out with no conflicts)\n")
	}
	return runFind(ctx, req, format, calendarInsert, argCount)
}

// printPartialNote prints the partial-coverage caveat above find output, so a
// ranked list or an empty answer is never read as the full market (MIK-8088).
func printPartialNote(note string) {
	if note == "" {
		return
	}
	fmt.Printf("Partial coverage: %s\n\n", note)
}
