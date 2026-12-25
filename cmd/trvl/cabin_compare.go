package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"

	"github.com/MikkoParkkola/trvl/internal/flights"
	"github.com/MikkoParkkola/trvl/internal/models"
)

// cabinSpec defines a cabin class to search.
type cabinSpec struct {
	Name  string
	Class models.CabinClass
}

var cabinClasses = []cabinSpec{
	{"Economy", models.Economy},
	{"Premium Economy", models.PremiumEconomy},
	{"Business", models.Business},
	{"First", models.First},
}

// cabinResult holds the best flight for a single cabin class.
type cabinResult struct {
	Cabin    string
	Price    float64
	Currency string
	Airline  string
	Stops    int
	Duration int // minutes
	Error    string
	// ProviderStatuses explains a failed or partial cabin search (MIK-8041).
	ProviderStatuses []models.ProviderStatus `json:"provider_statuses,omitempty"`
}

// runCabinComparison searches all 4 cabin classes in parallel and
// displays a side-by-side comparison table.
func runCabinComparison(ctx context.Context, origins, destinations []string, date string, baseOpts flights.SearchOptions, format string) error {
	results := make([]cabinResult, len(cabinClasses))
	errs := make([]error, len(cabinClasses))
	var wg sync.WaitGroup
	// One user action: the first cabin (economy) asks Google its page, the
	// other cabins are priced by the other providers (MIK-11488 RT.7).
	action := flights.WithGoogleGrant(ctx)

	// search fills in one cabin; its context says whether it may ask Google.
	search := func(ctx context.Context, idx int, spec cabinSpec) {
		opts := baseOpts
		opts.CabinClass = spec.Class

		var result *models.FlightSearchResult
		var err error
		if len(origins) > 1 || len(destinations) > 1 {
			result, err = flights.SearchMultiAirport(ctx, origins, destinations, date, opts)
		} else {
			result, err = flights.SearchFlights(ctx, origins[0], destinations[0], date, opts)
		}

		if err != nil {
			results[idx] = cabinResult{Cabin: spec.Name, Error: err.Error()}
			if result != nil {
				results[idx].ProviderStatuses = result.ProviderStatuses
				errs[idx] = withFailureLines(err, result.ProviderStatuses)
			} else {
				errs[idx] = err
			}
			return
		}
		if !result.Success || len(result.Flights) == 0 {
			results[idx] = cabinResult{Cabin: spec.Name, Error: "no flights", ProviderStatuses: result.ProviderStatuses}
			return
		}

		best := result.Flights[0]
		airline := ""
		duration := 0
		if len(best.Legs) > 0 {
			airline = best.Legs[0].Airline
			duration = best.Legs[0].Duration
		}

		results[idx] = cabinResult{
			Cabin:    spec.Name,
			Price:    best.Price,
			Currency: best.Currency,
			Airline:  airline,
			Stops:    best.Stops,
			Duration: duration,
			// Kept on success too, so a partial search stays visible.
			ProviderStatuses: result.ProviderStatuses,
		}
	}
	for i, spec := range cabinClasses {
		cabinCtx := action
		if i > 0 {
			cabinCtx = flights.WithoutGooglePage(action)
		}
		wg.Go(func() { search(cabinCtx, i, spec) })
	}

	wg.Wait()
	// Every cabin failing is a failed command, not an empty comparison.
	failure := allCabinsFailed(errs)

	if format == "json" {
		if err := models.FormatJSON(os.Stdout, results); err != nil {
			return err
		}
		return afterOwnJSON(failure)
	}

	printPartyNote(baseOpts.Party())
	printCabinTable(fmt.Sprintf("%s → %s", strings.Join(origins, ","), strings.Join(destinations, ",")), date, results)
	// A person watching gets Google's fares for the other cabins too, one page
	// at a time, unless Google did not answer the first (MIK-11547).
	if failure != nil || !stdoutIsTerminal() || !models.GoogleAnswered(results[0].ProviderStatuses) {
		return failure
	}
	googlePass(ctx, len(results)-1, "cabins", func(ctx context.Context) {
		for i := 1; i < len(results); i++ {
			had := results[i]
			search(flights.WithGoogleGrant(ctx), i, cabinClasses[i])
			if ctx.Err() != nil {
				results[i] = had // interrupted: this cabin was not searched
				return
			}
			answered := models.GoogleAnswered(results[i].ProviderStatuses)
			results[i] = betterCabin(had, results[i])
			if !answered {
				return // no page after a refusal; the table names it
			}
		}
	})
	printCabinTable(strings.Join(origins, ",")+" → "+strings.Join(destinations, ","), date, results)
	return nil
}

// betterCabin is the lower fare of two searches of one cabin moments apart,
// with the later search's sources.
func betterCabin(had, now cabinResult) cabinResult {
	priced := func(c cabinResult) bool { return c.Error == "" && c.Price > 0 }
	if priced(now) && (!priced(had) || (now.Currency == had.Currency && now.Price < had.Price)) {
		return now
	}
	if len(now.ProviderStatuses) > 0 {
		had.ProviderStatuses = now.ProviderStatuses
	}
	return had
}

func withFailureLines(err error, statuses []models.ProviderStatus) error {
	if lines := models.ProviderFailureLines(statuses); lines != "" {
		return fmt.Errorf("%w\n%s", err, lines)
	}
	return err
}

// allCabinsFailed returns the joined errors when no cabin search succeeded.
func allCabinsFailed(errs []error) error {
	for _, err := range errs {
		if err == nil {
			return nil
		}
	}
	return errors.Join(errs...)
}

// printPartyNote says once, above a table, whom its prices cover.
func printPartyNote(party int) {
	if party > 1 {
		fmt.Printf("Prices are the total for all %d travellers.\n\n", party)
	}
}

// printCabinTable renders the cabin comparison, marking cabins whose search
// was partial and naming the providers that failed.
func printCabinTable(route, date string, results []cabinResult) {
	models.Banner(os.Stdout, "✈️", fmt.Sprintf("Cabin Comparison · %s · %s", route, date), "All cabin classes")
	fmt.Println()

	headers := []string{"Cabin", "Best Price", "Airline", "Stops", "Duration"}
	var rows [][]string

	var partial []string
	for _, r := range results {
		note := models.PartialCoverageNote(r.ProviderStatuses)
		if note != "" {
			partial = append(partial, fmt.Sprintf("Partial coverage (%s): %s", r.Cabin, note))
		}
		if r.Error != "" {
			msg := r.Error
			if msg == "no flights" && note != "" {
				msg = "no flights (partial coverage)" // absence is not known
			}
			rows = append(rows, []string{r.Cabin, "—", "—", "—", msg})
			continue
		}
		stopLabel := "nonstop"
		if r.Stops == 1 {
			stopLabel = "1 stop"
		} else if r.Stops > 1 {
			stopLabel = fmt.Sprintf("%d stops", r.Stops)
		}
		dur := "—"
		if r.Duration > 0 {
			dur = fmt.Sprintf("%dh %dm", r.Duration/60, r.Duration%60)
		}
		rows = append(rows, []string{
			r.Cabin,
			fmt.Sprintf("%s %.0f", r.Currency, r.Price),
			r.Airline,
			stopLabel,
			dur,
		})
	}

	models.FormatTable(os.Stdout, headers, rows)
	// Name failed providers per cabin, so a priced row or "no flights" from a
	// partial search is not read as the whole market (MIK-8088).
	for _, line := range partial {
		fmt.Printf("\n%s\n", line)
	}
}
