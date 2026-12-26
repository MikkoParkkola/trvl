package flights

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/MikkoParkkola/trvl/internal/models"
)

// maxConcurrentDateSearches limits the number of parallel flight searches
// when scanning a date range. This prevents overwhelming Google's API while
// still providing ~3x speedup over sequential execution.
const maxConcurrentDateSearches = 3

// searchDateFlights is the per-day search SearchDates runs. Tests replace it
// so a date range can be checked offline.
var searchDateFlights = SearchFlightsWithClient

// confirmDateFlights searches a calendar day again; tests replace it too.
var confirmDateFlights = confirmReturnDay

// DateSearchOptions configures a date-range price search.
type DateSearchOptions struct {
	FromDate  string // Start of date range (YYYY-MM-DD); default: tomorrow
	ToDate    string // End of date range (YYYY-MM-DD); default: FromDate + 30 days
	Duration  int    // Trip duration in days (for round-trip); 0 = one-way
	RoundTrip bool   // Search round-trip prices
	Adults    int    // Number of adults (default: 1)
	Currency  string // Currency a round trip ranks and reports in; "" lets the search choose
}

// defaults fills in zero-value fields.
func (o *DateSearchOptions) defaults() {
	if o.Adults <= 0 {
		o.Adults = 1
	}
	if o.FromDate == "" {
		o.FromDate = time.Now().AddDate(0, 0, 1).Format("2006-01-02")
	}
	if o.ToDate == "" {
		from, err := models.ParseDate(o.FromDate)
		if err == nil {
			o.ToDate = from.AddDate(0, 0, 30).Format("2006-01-02")
		}
	}
	if o.RoundTrip && o.Duration <= 0 {
		o.Duration = 7
	}
}

type dateProgressKey struct{}

// WithDateProgress has fn told each time a day of a date search made with ctx
// is finished: the nights away (0 for one-way), the days done and the days to
// search. Calls come one at a time.
func WithDateProgress(ctx context.Context, fn func(nights, done, total int)) context.Context {
	return context.WithValue(ctx, dateProgressKey{}, fn)
}

// dayCounter returns the function a day's search calls when it is finished.
func dayCounter(ctx context.Context, nights, total int) func() {
	fn, ok := ctx.Value(dateProgressKey{}).(func(nights, done, total int))
	if !ok {
		return func() {}
	}
	var (
		mu   sync.Mutex
		done int
	)
	return func() {
		mu.Lock()
		defer mu.Unlock()
		done++
		fn(nights, done, total)
	}
}

// SearchDates searches for the cheapest flight prices across a date range.
//
// It performs individual flight searches for each date in the range and
// collects the minimum price found. This mirrors the approach used by fli's
// date search functionality.
//
// For round-trip searches, each departure date is paired with a return date
// that is Duration days later.
func SearchDates(ctx context.Context, origin, destination string, opts DateSearchOptions) (*models.DateSearchResult, error) {
	opts.defaults()
	// Every day of the sweep, and every route into it (--legacy, the calendar
	// fallback, the trip optimizer, smart dates), skips Google Flights.
	ctx = withDateSweep(ctx)

	if origin == "" || destination == "" {
		return &models.DateSearchResult{
			Error: "origin and destination are required",
		}, fmt.Errorf("origin and destination are required")
	}

	fromDate, err := models.ParseDate(opts.FromDate)
	if err != nil {
		return nil, fmt.Errorf("invalid from_date %q: %w", opts.FromDate, err)
	}

	toDate, err := models.ParseDate(opts.ToDate)
	if err != nil {
		return nil, fmt.Errorf("invalid to_date %q: %w", opts.ToDate, err)
	}

	if toDate.Before(fromDate) {
		return nil, fmt.Errorf("to_date %s is before from_date %s", opts.ToDate, opts.FromDate)
	}

	// The shared client: Kiwi and Skiplagged answer only through it, and a
	// sweep that skips Google depends on them. It also shares the Google pause
	// and rate limiter with every other search in the process.
	client := DefaultClient()

	// Collect all dates to search.
	var searchDates []time.Time
	for d := fromDate; !d.After(toDate); d = d.AddDate(0, 0, 1) {
		searchDates = append(searchDates, d)
	}

	// Search dates concurrently with bounded parallelism.
	type dateResult struct {
		dp  models.DatePriceResult
		ok  bool
		idx int // original index for stable ordering
		// fail is set when the day priced nothing and did not finish.
		fail *dayFail
		day  sweepDay
	}

	stops := stopsOf(ctx)
	// A round trip pairs two legs whose times must fit: its days ask Kiwi alone.
	if !opts.RoundTrip {
		ctx = withKiwiWindow(ctx, origin, destination, searchDates, SearchOptions{Adults: opts.Adults, Currency: opts.Currency})
	}

	var fares returnFares
	if opts.RoundTrip && opts.Duration > 0 {
		if ctx.Value(returnFaresKey{}) == nil {
			ctx = WithReturnPrices(ctx, origin, destination, opts, []int{opts.Duration})
		}
		fares, _ = ctx.Value(returnFaresKey{}).(returnFares)
	}
	calendar, kiwi := fares.cheapest[opts.Duration], fares.kiwi[opts.Duration]
	confirm := calendarDaysToConfirm(fares.cheapest)[opts.Duration]

	results := make([]dateResult, len(searchDates))
	sem := make(chan struct{}, maxConcurrentDateSearches)
	var wg sync.WaitGroup

	// A day keeps its calendar price unless it is one to confirm.
	stands := func(d time.Time) bool {
		day := d.Format("2006-01-02")
		return calendar[day].Price > 0 && !confirm[day]
	}
	toSearch := 0
	for _, d := range searchDates {
		if !stands(d) {
			toSearch++
		}
	}
	nights := 0
	if opts.RoundTrip {
		nights = opts.Duration
	}
	finished := dayCounter(ctx, nights, toSearch)

	for i, d := range searchDates {
		if stands(d) {
			continue
		}
		wg.Add(1)
		go func(idx int, date time.Time) {
			defer wg.Done()
			defer finished()

			// Acquire semaphore slot.
			sem <- struct{}{}
			defer func() { <-sem }()

			// Check if context is cancelled before starting. A skipped day did
			// not finish, so a cancelled scan is not an empty range.
			if err := ctx.Err(); err != nil {
				results[idx].fail = dayFailure(date.Format("2006-01-02"), nil, err)
				results[idx].day = sweepDay{date: date.Format("2006-01-02"), err: err}
				return
			}

			dateStr := date.Format("2006-01-02")

			searchOpts := SearchOptions{
				Adults:   opts.Adults,
				Currency: opts.Currency,
			}
			if opts.RoundTrip && opts.Duration > 0 {
				returnDate := date.AddDate(0, 0, opts.Duration)
				searchOpts.ReturnDate = returnDate.Format("2006-01-02")
			}

			search := searchDateFlights
			if confirm[dateStr] {
				search = confirmDateFlights
			}
			result, err := search(ctx, client, origin, destination, dateStr, searchOpts)
			results[idx].day = sweepDay{date: dateStr, res: result, err: err}
			if result != nil {
				for _, st := range result.ProviderStatuses {
					stops.note(st)
				}
			}
			if err != nil {
				results[idx].fail = dayFailure(dateStr, result, err)
				return
			}

			if !result.Success || len(result.Flights) == 0 {
				results[idx].fail = dayFailure(dateStr, result, nil)
				return
			}

			// Find the representative flight for this date. Round 22 found this
			// picked the raw-magnitude cheapest positive price across ALL
			// currencies on the date, before livecheck.cheapestByCurrency ever
			// saw the aggregated per-date results -- e.g. an 80 GBP fare could
			// displace a 100 EUR fare here, silently discarding the EUR sibling
			// a EUR watch needed. Group by currency first so a same-currency
			// (or, absent one, the largest same-currency group) fare is never
			// lost to a cheaper foreign-currency quote at this stage.
			cheapest := cheapestFlightByCurrency(result.Flights)
			if cheapest == nil {
				results[idx].fail = dayFailure(dateStr, result, nil)
				return // no priced flights for this date
			}

			dp := models.DatePriceResult{
				Date:     dateStr,
				Price:    cheapest.Price,
				Currency: cheapest.Currency,
			}
			if len(cheapest.Legs) > 0 {
				dp.Airline, dp.AirlineCode = cheapest.Legs[0].Airline, cheapest.Legs[0].AirlineCode
			}
			if searchOpts.ReturnDate != "" {
				dp.ReturnDate = searchOpts.ReturnDate
				dp.FareType, dp.Warning = dateFareKind(cheapest)
			}

			results[idx] = dateResult{dp: dp, ok: true, idx: idx, day: results[idx].day}
			results[idx].day.priced = true
		}(i, d)
	}

	wg.Wait()

	// Collect successful results in date order. With no day priced, any day
	// not fully searched makes the range a failed search, so a price watch
	// never records "nothing found" from part of the market.
	var dates []models.DatePriceResult
	var fails []*dayFail
	days := make([]sweepDay, 0, len(results))
	note := dateSweepNote
	for i, r := range results {
		day := searchDates[i].Format("2006-01-02")
		if cal, ok := calendar[day]; ok {
			var found *models.DatePriceResult
			if r.ok {
				found = &r.dp
			}
			if calendarPriceStands(cal, found, r.day.res) {
				dates = append(dates, cal)
				if cal.Approximate {
					note = calendarNote
				}
				continue
			}
			if k, ok := kiwi[day]; ok && (found == nil || k.Price < found.Price) {
				dates = append(dates, k)
				continue
			}
		}
		if r.ok {
			dates = append(dates, r.dp)
		}
		fails = append(fails, r.fail)
		if r.day.date == "" {
			r.day.date = day
		}
		days = append(days, r.day)
	}
	partial := sweepPartial(days, stops)

	tripType := "one_way"
	if opts.RoundTrip {
		tripType = "round_trip"
	}
	dateRange := fmt.Sprintf("%s to %s", opts.FromDate, opts.ToDate)

	// No day priced while some day did not finish: a failed search, not an
	// empty one, so a price watch does not record "nothing found" (MIK-11488).
	// The error is returned in the result, where callers read why it failed.
	if f := rangeFailure(fails); len(dates) == 0 && f != nil {
		return &models.DateSearchResult{
			TripType:  tripType,
			DateRange: dateRange,
			Error:     "no date priced; " + f.date + ": " + f.msg,
			Note:      dateSweepNote,
			Partial:   partial,
		}, nil
	}

	// Sort by date (already in order from results array, but be explicit).
	sort.Slice(dates, func(i, j int) bool {
		return dates[i].Date < dates[j].Date
	})

	return &models.DateSearchResult{
		Success:   true,
		Count:     len(dates),
		TripType:  tripType,
		DateRange: dateRange,
		Dates:     dates,
		Note:      note,
		Partial:   partial,
	}, nil
}

// dateSweepNote is said once per sweep result.
const dateSweepNote = "Where dates were priced one by one, Google Flights was not asked: it answers one results page per date, and a page per day would exceed its request budget. Those prices come from the other sources."

// dateFareKind names what a round-trip day's price is. A fare typed by its
// provider or by the composer keeps that type. An untyped fare counts as a
// native round-trip fare only when it carries one of the native round-trip
// booking warnings tagNativeRoundTrip adds to an outbound-only fare: its price
// is the provider's starting round-trip total, and that warning goes with it.
// Any other untyped fare stays untyped, so nothing unknown is labelled.
func dateFareKind(f *models.FlightResult) (models.FareType, string) {
	switch f.FareType {
	case models.FareSplitTickets, models.FareRoundTrip:
		return f.FareType, ""
	}
	for _, w := range f.Warnings {
		if w == googleNativeRoundTripWarning || w == kiwiNativeRoundTripWarning {
			return models.FareRoundTrip, w
		}
	}
	return "", ""
}

// cheapestFlightByCurrency picks a representative flight for one date without
// ever comparing prices across different currencies. It mirrors
// livecheck.cheapestByCurrency's grouping tiers (that function can't be
// imported directly here: livecheck already imports flights, and Go forbids
// the reverse). This call site has no preferred/watch currency to prioritize
// -- SearchDates runs before any watch is known -- so it starts at the
// "largest same-currency group" tier: group positive-priced flights by
// normalized (trimmed, uppercased) currency, pick the largest group
// (lexicographically-smallest currency code breaks ties, for determinism),
// and return the cheapest flight within it. Falls back to the cheapest
// currencyless flight if none carry a currency, and nil if nothing is
// priced. Found by GPT second-opinion review, 2026-07-30 (round 22).
func cheapestFlightByCurrency(items []models.FlightResult) *models.FlightResult {
	byCur := map[string][]int{}
	for i := range items {
		if items[i].Price <= 0 {
			continue
		}
		cur := strings.ToUpper(strings.TrimSpace(items[i].Currency))
		byCur[cur] = append(byCur[cur], i)
	}

	pick := func(idxs []int) *models.FlightResult {
		if len(idxs) == 0 {
			return nil
		}
		best := &items[idxs[0]]
		for _, i := range idxs[1:] {
			if items[i].Price < best.Price {
				best = &items[i]
			}
		}
		return best
	}

	var knownCurrencies []string
	for cur := range byCur {
		if cur != "" {
			knownCurrencies = append(knownCurrencies, cur)
		}
	}
	switch {
	case len(knownCurrencies) == 1:
		return pick(byCur[knownCurrencies[0]])
	case len(knownCurrencies) > 1:
		chosenCur, chosenCount := "", -1
		for _, cur := range knownCurrencies {
			n := len(byCur[cur])
			if n > chosenCount || (n == chosenCount && cur < chosenCur) {
				chosenCur, chosenCount = cur, n
			}
		}
		return pick(byCur[chosenCur])
	}
	return pick(byCur[""])
}
