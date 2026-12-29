package main

import (
	"context"
	"fmt"
	"io"
	"math"
	"os"
	"slices"
	"sort"
	"strings"

	"github.com/MikkoParkkola/trvl/internal/destinations"
	"github.com/MikkoParkkola/trvl/internal/flights"
	"github.com/MikkoParkkola/trvl/internal/models"
	"github.com/spf13/cobra"
	"golang.org/x/term"
)

func datesCmd() *cobra.Command {
	var (
		fromDate       string
		toDate         string
		duration       int
		minDuration    int
		maxDuration    int
		roundTrip      bool
		adults         int
		format         string
		legacy         bool
		targetCurrency string
		noGeo          bool
	)

	cmd := &cobra.Command{
		Use:   "dates [ORIGIN] DESTINATION",
		Short: "Find cheapest flight dates across a range",
		Long: `Search for the cheapest flight prices across a date range.

ORIGIN and DESTINATION are cities ("New York") or airport codes (JFK). ORIGIN is
optional: omit it and trvl resolves it from your saved home airport or, failing
that, your current location (geo-IP, best-effort; disable with --no-geo).

Each date in the range is priced separately by Kiwi and Skiplagged. Google
Flights is left out of this view because it would need one request per date.

Examples:
  trvl dates NRT --from 2026-06-01 --to 2026-06-30
  trvl dates HEL NRT --from 2026-06-01 --to 2026-06-30
  trvl dates HEL NRT --from 2026-06-01 --to 2026-06-30 --round-trip --duration 7
  trvl dates HEL NRT --from 2026-06-01 --to 2026-06-07 --format json`,
		Args: cobra.RangeArgs(1, 2),
		RunE: func(cmd *cobra.Command, args []string) error {
			var originArg, destination string
			if len(args) == 2 {
				originArg = args[0]
				destination = args[1]
			} else {
				destination = args[0]
			}
			origin, err := resolveCLIOrigin(cmd.Context(), originArg, format, noGeo)
			if err != nil {
				return err
			}
			destination, err = airportArg("destination", destination)
			if err != nil {
				return err
			}

			// Resolve the stay-duration range. --duration is the single-length
			// shorthand; --min-duration/--max-duration request a window of stay
			// lengths (the feature @RobertoReale forked fli to add). A range
			// only makes sense for a round trip, so it implies --round-trip.
			durations, err := durationRange(duration, minDuration, maxDuration)
			if err != nil {
				return err
			}
			if len(durations) > 1 {
				roundTrip = true
			}

			merged := &models.DateSearchResult{Success: true, TripType: tripTypeLabel(roundTrip)}
			ctx := cmd.Context()
			if term.IsTerminal(int(os.Stderr.Fd())) {
				ctx = flights.WithDateProgress(ctx, func(nights, done, total int) { printDateProgress(os.Stderr, nights, done, total) })
				if roundTrip {
					_, _ = fmt.Fprintln(os.Stderr, "Reading the prices of the whole range...")
				}
			}
			if roundTrip {
				ctx = flights.WithReturnPrices(ctx, origin, destination, flights.DateSearchOptions{
					FromDate: fromDate, ToDate: toDate, Adults: adults, Currency: targetCurrency,
				}, durations)
			}
			for _, d := range durations {
				result, err := runDateSearch(ctx, origin, destination, dateSearchParams{
					fromDate:  fromDate,
					toDate:    toDate,
					duration:  d,
					roundTrip: roundTrip,
					adults:    adults,
					currency:  targetCurrency,
				})
				if err != nil {
					return err
				}
				if len(durations) > 1 {
					labelStayPartial(result, d)
				}
				mergeDateResults(merged, result)
			}
			finalizeMergedDates(merged)

			if format == "json" {
				return models.FormatJSON(os.Stdout, merged)
			}
			return printDatesTable(cmd.Context(), targetCurrency, merged)
		},
	}

	cmd.Flags().StringVar(&fromDate, "from", "", "Start of date range (YYYY-MM-DD); default: tomorrow")
	cmd.Flags().StringVar(&toDate, "to", "", "End of date range (YYYY-MM-DD); default: from + 30 days")
	cmd.Flags().IntVar(&duration, "duration", 7, "Trip duration in days (for round-trip). Shorthand for --min-duration N --max-duration N")
	cmd.Flags().IntVar(&minDuration, "min-duration", 0, "Minimum stay length in nights for a flexible-duration window (round-trip)")
	cmd.Flags().IntVar(&maxDuration, "max-duration", 0, "Maximum stay length in nights for a flexible-duration window (round-trip)")
	cmd.Flags().BoolVar(&roundTrip, "round-trip", false, "Search round-trip prices")
	cmd.Flags().IntVar(&adults, "adults", 1, "Number of adult passengers; prices are the total for all travellers")
	cmd.Flags().StringVar(&format, "format", "table", "Output format: table, json")
	// --legacy chose the per-date search, which is now the only date search;
	// it stays accepted so existing scripts keep working.
	cmd.Flags().BoolVar(&legacy, "legacy", false, "Same as the default")
	_ = cmd.Flags().MarkHidden("legacy")
	cmd.Flags().StringVar(&targetCurrency, "currency", "", "Convert prices to this currency (e.g. EUR, USD). Empty = show API default")
	cmd.Flags().BoolVar(&noGeo, "no-geo", false, "Disable geo-IP origin detection (also via TRVL_NO_GEO=1)")

	cmd.ValidArgsFunction = airportCompletion

	return cmd
}

// dateSearchParams bundles the inputs for a single-duration date search.
type dateSearchParams struct {
	fromDate  string
	toDate    string
	duration  int
	roundTrip bool
	adults    int
	currency  string
}

// durationRange resolves the requested stay-length range into the explicit list
// of night counts to search. --duration is the single-length default;
// --min-duration/--max-duration request a window. Either bound alone fills in
// the other. Returns an error for an invalid (min > max or non-positive) range.
func durationRange(duration, minDuration, maxDuration int) ([]int, error) {
	if minDuration == 0 && maxDuration == 0 {
		if duration <= 0 {
			return []int{1}, nil
		}
		return []int{duration}, nil
	}
	lo, hi := minDuration, maxDuration
	if lo == 0 {
		lo = hi
	}
	if hi == 0 {
		hi = lo
	}
	if lo <= 0 {
		return nil, fmt.Errorf("--min-duration must be at least 1")
	}
	if lo > hi {
		return nil, fmt.Errorf("--min-duration (%d) cannot exceed --max-duration (%d)", lo, hi)
	}
	out := make([]int, 0, hi-lo+1)
	for d := lo; d <= hi; d++ {
		out = append(out, d)
	}
	return out, nil
}

// printDateProgress rewrites one line in the terminal as the days are searched.
func printDateProgress(w io.Writer, nights, done, total int) {
	stay := ""
	if nights > 0 {
		stay = fmt.Sprintf(", stays of %d nights", nights)
	}
	end := ""
	if done == total {
		end = "\n"
	}
	_, _ = fmt.Fprintf(w, "\rChecking single days: %d of %d%s%s", done, total, stay, end)
}

// runDateSearch runs one per-date search for a single stay length.
func runDateSearch(ctx context.Context, origin, destination string, p dateSearchParams) (*models.DateSearchResult, error) {
	return flights.SearchCalendar(ctx, origin, destination, flights.CalendarOptions{
		FromDate:   p.fromDate,
		ToDate:     p.toDate,
		TripLength: p.duration,
		RoundTrip:  p.roundTrip,
		Adults:     p.adults,
		Currency:   p.currency,
	})
}

// labelStayPartial names the stay length a partial statement belongs to, so a
// flexible-stay search tells which length's days were not fully searched.
func labelStayPartial(r *models.DateSearchResult, nights int) {
	if r != nil && r.Partial != "" {
		r.Partial = fmt.Sprintf("%d nights: %s", nights, r.Partial)
	}
}

// mergeDateResults appends one search's dated prices into the accumulator.
// Failed sub-searches (Success=false) contribute no prices; their note (a
// source not asked) and the first failure's error are kept, so
// finalizeMergedDates can tell a failed range from an empty one.
func mergeDateResults(into, from *models.DateSearchResult) {
	if from != nil && !strings.Contains(into.Note, from.Note) {
		into.Note = strings.TrimSpace(into.Note + " " + from.Note)
	}
	// Each stay length searched its own days; keep every gap it reports.
	if from != nil && from.Partial != "" && !strings.Contains(into.Partial, from.Partial) {
		into.Partial = strings.TrimSpace(into.Partial + " " + from.Partial)
	}
	if from != nil && !from.Success && into.Error == "" {
		into.Error = from.Error
		if into.Error == "" {
			into.Error = "date search failed"
		}
	}
	if from == nil || !from.Success {
		return
	}
	into.Dates = append(into.Dates, from.Dates...)
	if into.DateRange == "" {
		into.DateRange = from.DateRange
	}
}

// finalizeMergedDates dedupes (by depart+return date), sorts by price ascending,
// and sets the count on a merged multi-duration result.
func finalizeMergedDates(r *models.DateSearchResult) {
	seen := make(map[string]bool, len(r.Dates))
	deduped := r.Dates[:0]
	for _, d := range r.Dates {
		key := d.Date + "|" + d.ReturnDate
		if seen[key] {
			continue
		}
		seen[key] = true
		deduped = append(deduped, d)
	}
	r.Dates = deduped
	sortDatesByCurrency(r.Dates, "")
	r.Count = len(r.Dates)
	// No prices and a sub-search that failed: a failed range, not an empty
	// one, so it never reads as "no prices" (MIK-11488 row 1.6). Prices from
	// another duration keep the range a success; the error is then dropped.
	if r.Count == 0 && r.Error != "" {
		r.Success = false
		return
	}
	r.Error = ""
}

// sortDatesByCurrency orders a range's prices without comparing amounts in
// different currencies: the preferred currency (else the most common one)
// first, by price, then each other currency in order of first appearance.
func sortDatesByCurrency(dates []models.DatePriceResult, preferred string) {
	rank := map[string]int{}
	count := map[string]int{}
	for _, d := range dates {
		if _, ok := rank[d.Currency]; !ok {
			rank[d.Currency] = len(rank)
		}
		count[d.Currency]++
	}
	if preferred == "" {
		for c, n := range count {
			if preferred == "" || n > count[preferred] || (n == count[preferred] && rank[c] < rank[preferred]) {
				preferred = c
			}
		}
	}
	rank[preferred] = -1
	sort.SliceStable(dates, func(i, j int) bool {
		if ri, rj := rank[dates[i].Currency], rank[dates[j].Currency]; ri != rj {
			return ri < rj
		}
		return dates[i].Price < dates[j].Price
	})
}

// tripTypeLabel maps the round-trip flag to the result's trip_type string.
func tripTypeLabel(roundTrip bool) string {
	if roundTrip {
		return "round_trip"
	}
	return "one_way"
}

// printDatesTable renders date price results as an ASCII table.
// If targetCurrency is set and differs from API currency, converts prices.
func printDatesTable(ctx context.Context, targetCurrency string, result *models.DateSearchResult) error {
	// Said once, whatever follows: a source the range did not ask.
	if result.Note != "" {
		fmt.Println(result.Note)
		fmt.Println()
	}
	// The days not fully searched, so a missing day never reads as no fare.
	if result.Partial != "" {
		fmt.Println(result.Partial)
		fmt.Println()
	}
	if !result.Success {
		_, _ = fmt.Fprintf(os.Stderr, "Search failed: %s\n", result.Error)
		return nil
	}

	if result.Count == 0 {
		fmt.Println("No prices found for the given date range.")
		return nil
	}

	// Convert prices if --currency specified.
	if targetCurrency != "" {
		for i := range result.Dates {
			if result.Dates[i].Currency != targetCurrency && result.Dates[i].Price > 0 {
				converted, cur := destinations.ConvertCurrency(ctx, result.Dates[i].Price, result.Dates[i].Currency, targetCurrency)
				result.Dates[i].Price = math.Round(converted)
				result.Dates[i].Currency = cur
			}
		}
		// Re-ordered after converting: a converted price sorts with its new
		// currency, one that could not be converted after it.
		sortDatesByCurrency(result.Dates, targetCurrency)
	}

	fmt.Printf("Cheapest prices: %s (%s, %d dates)\n\n", result.DateRange, result.TripType, result.Count)

	headers := []string{"Date", "Price"}
	if result.TripType == "round_trip" {
		headers = append(headers, "Return", "Fare")
	}

	var rows [][]string
	// Each booking warning once, in the order first seen, below the table.
	var warnings []string
	for _, d := range result.Dates {
		row := []string{
			d.Date,
			formatPrice(d.Price, d.Currency),
		}
		if result.TripType == "round_trip" {
			row = append(row, d.ReturnDate, fareLabel(d))
			if d.Warning != "" && !slices.Contains(warnings, d.Warning) {
				warnings = append(warnings, d.Warning)
			}
		}
		rows = append(rows, row)
	}

	models.FormatTable(os.Stdout, headers, rows)
	for _, w := range warnings {
		fmt.Printf("\n\"round trip, from\": %s\n", w)
	}
	return nil
}

// fareLabel says in words what a round-trip day's price is.
func fareLabel(d models.DatePriceResult) string {
	switch {
	case d.Approximate:
		return "approximate"
	case d.FareType == models.FareSplitTickets:
		return "separate tickets"
	case d.FareType == models.FareRoundTrip && d.Warning != "":
		return "round trip, from"
	case d.FareType == models.FareRoundTrip:
		return "round trip"
	}
	return ""
}
