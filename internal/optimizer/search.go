package optimizer

import (
	"context"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/MikkoParkkola/trvl/internal/batchexec"
	"github.com/MikkoParkkola/trvl/internal/flights"
	"github.com/MikkoParkkola/trvl/internal/models"
)

// searchCandidates executes flight searches for candidates within the API budget.
// It prioritizes the baseline (direct) search first, then alternatives.
//
// Date-flex candidates are priced first (resolveFlexDatesViaCalendar).
func searchCandidates(ctx context.Context, candidates []*candidate, client *batchexec.Client, input OptimizeInput) string {
	budget, action := int64(input.MaxAPICalls), flights.WithGoogleGrant(ctx) // one page per run: see searchCtx
	var used atomic.Int64

	// Flex-date hint first, with at most half of the time left, so the
	// baseline and the other candidates still have time to run.
	sweep := flights.WithDateSweep(ctx)
	hintCtx, cancelHint := halfTimeLeft(sweep)
	note := resolveFlexDatesViaCalendar(hintCtx, candidates, input, &used, budget)
	cancelHint()

	// Sort remaining candidates: baseline (no hacks) first, then by transfer cost.
	var remaining []*candidate
	for _, c := range candidates {
		if c.searched || c.prePriced {
			continue // already resolved (date-flex or pre-priced ground)
		}
		remaining = append(remaining, c)
	}
	sort.SliceStable(remaining, func(i, j int) bool {
		// Baseline first.
		if len(remaining[i].hackTypes) == 0 {
			return true
		}
		if len(remaining[j].hackTypes) == 0 {
			return false
		}
		return remaining[i].transferCost < remaining[j].transferCost
	})

	// Use semaphore for concurrency control (max 4 parallel searches).
	sem := make(chan struct{}, 4)
	var wg sync.WaitGroup

	for _, c := range remaining {
		if ctx.Err() != nil {
			break
		}
		// Claimed in sorted order: the baseline gets its unit first.
		if used.Add(1) > budget {
			break
		}

		c := c
		wg.Add(1)
		sem <- struct{}{} // acquire

		go func() {
			defer wg.Done()
			defer func() { <-sem }() // release

			opts := flights.SearchOptions{
				SortBy:   models.SortCheapest,
				Adults:   input.Guests,
				Currency: input.Currency, // Force consistent currency across all candidates
			}
			if c.returnDate != "" {
				opts.ReturnDate = c.returnDate
			}

			result, err := candidateSearch(searchCtx(c, action, sweep), client, c.origin, c.dest, c.departDate, opts)
			if err != nil || result == nil || !result.Success || len(result.Flights) == 0 {
				return
			}

			c.searched = true
			c.flights = result.Flights
			if len(result.Flights) > 0 && result.Flights[0].Currency != "" {
				c.currency = result.Flights[0].Currency
			}
		}()
	}

	wg.Wait()
	return withUnpriced(note, candidates)
}

// halfTimeLeft caps a step at half the caller's remaining deadline, if any.
func halfTimeLeft(ctx context.Context) (context.Context, context.CancelFunc) {
	deadline, ok := ctx.Deadline()
	if !ok {
		return context.WithCancel(ctx)
	}
	return context.WithTimeout(ctx, time.Until(deadline)/2)
}

// searchCalendar is the date-range search; tests replace it to stay offline.
var searchCalendar = flights.SearchCalendar

// resolveFlexDatesViaCalendar prices the flex window with one date-range
// search. That search runs one flight search per day (Kiwi and Skiplagged), so
// it costs one budget unit per day; when that would leave no unit for the
// baseline it is skipped and the flex days are searched one by one. A failed
// or partial range comes back as a note, so it is reported, not dropped.
func resolveFlexDatesViaCalendar(ctx context.Context, candidates []*candidate, input OptimizeInput, used *atomic.Int64, budget int64) string {
	if input.FlexDays <= 0 {
		return ""
	}

	flexCandidates := make(map[string]*candidate) // departDate -> candidate
	for _, c := range candidates {
		if len(c.hackTypes) == 1 && c.hackTypes[0] == "date_flex" {
			flexCandidates[c.departDate] = c
		}
	}
	if len(flexCandidates) == 0 {
		return ""
	}

	days := int64(2*input.FlexDays + 1)
	// One unit stays for the baseline (direct) search, which runs after.
	if used.Load()+days >= budget {
		return ""
	}
	used.Add(days)

	origin := strings.ToUpper(input.Origin)
	dest := strings.ToUpper(input.Destination)

	// Compute the date range covering all flex days.
	fromDate := shiftDate(input.DepartDate, -input.FlexDays)
	toDate := shiftDate(input.DepartDate, input.FlexDays)
	if fromDate == "" || toDate == "" {
		return ""
	}

	tripLength := 0
	roundTrip := input.ReturnDate != ""
	if roundTrip {
		departT, err1 := models.ParseDate(input.DepartDate)
		returnT, err2 := models.ParseDate(input.ReturnDate)
		if err1 == nil && err2 == nil {
			tripLength = int(returnT.Sub(departT).Hours() / 24)
		}
	}

	calResult, err := searchCalendar(ctx, origin, dest, flights.CalendarOptions{
		FromDate:   fromDate,
		ToDate:     toDate,
		TripLength: tripLength,
		RoundTrip:  roundTrip,
		Adults:     input.Guests,
		Currency:   input.Currency,
	})
	switch {
	case err != nil:
		return "flex-date prices: " + err.Error()
	case calResult == nil:
		return ""
	case !calResult.Success:
		return strings.TrimSpace("flex-date prices failed: " + calResult.Error + " " + calResult.Partial + " " + calResult.Note)
	}

	for _, dp := range calResult.Dates {
		if c, ok := flexCandidates[dp.Date]; ok && dp.Price > 0 {
			c.searched = true
			c.currency = dp.Currency
			c.flights = []models.FlightResult{
				{Price: dp.Price, Currency: dp.Currency, Legs: []models.FlightLeg{{Airline: dp.Airline, AirlineCode: dp.AirlineCode}}},
			}
		}
	}
	if rest := strings.TrimSpace(calResult.Partial + " " + calResult.Note); rest != "" {
		return "flex-date prices: " + rest
	}
	return ""
}
