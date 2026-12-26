package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"time"

	"github.com/MikkoParkkola/trvl/internal/batchexec"
	"github.com/MikkoParkkola/trvl/internal/models"
	"github.com/MikkoParkkola/trvl/internal/searchctx"
	"github.com/MikkoParkkola/trvl/internal/trip"
	"github.com/MikkoParkkola/trvl/internal/watch"
	"github.com/spf13/cobra"
	"golang.org/x/term"
)

// optimizeMultiCity is the optimiser behind `trvl multi-city`; tests replace it.
var optimizeMultiCity = trip.OptimizeMultiCity

// datesValue is multi-city's --dates: every date as given, from one
// START,END value or from the flag given twice, blank ones kept. pflag's own
// list flag drops a blank value, so "--dates= --dates=END" would make END the
// departure; here the blank departure stays and is refused.
type datesValue []string

func (d *datesValue) String() string { return "[" + strings.Join(*d, ",") + "]" }
func (d *datesValue) Type() string   { return "stringSlice" }
func (d *datesValue) Set(s string) error {
	*d = append(*d, strings.Split(s, ",")...)
	return nil
}
func (d *datesValue) Append(s string) error    { *d = append(*d, s); return nil }
func (d *datesValue) Replace(v []string) error { *d = append((*d)[:0], v...); return nil }
func (d *datesValue) GetSlice() []string       { return *d }

func multiCityCmd() *cobra.Command {
	var (
		visit          []string
		dates          datesValue
		formatOut      string
		targetCurrency string
		nights         []int
	)

	cmd := &cobra.Command{
		Use:   "multi-city HOME",
		Short: "Optimize routing order for a multi-city trip",
		Long: `Find the cheapest order to visit multiple cities.

HOME is your home IATA airport code (e.g. HEL, JFK).
The optimizer tries all permutations of the visit order to find
the route with the lowest total flight cost.

Each flight is priced on the day it leaves. Give the nights in each city
with --nights; without it they are spread evenly between the two dates.

Maximum 6 cities. With 4 or more, the 3 most promising orders are priced
on their real days.

Examples:
  trvl multi-city HEL --visit BCN,ROM,PAR --dates 2026-07-01,2026-07-21
  trvl multi-city JFK --visit LHR,CDG,FCO,BCN --dates 2026-08-01,2026-08-21
  trvl multi-city HEL --visit BCN,ROM --dates 2026-07-01 --nights 4,3
  trvl multi-city HEL --visit BCN,ATH --dates 2026-06-01,2026-06-14 --format json`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			home := strings.ToUpper(args[0])

			if err := models.ValidateIATA(home); err != nil {
				return fmt.Errorf("invalid home airport: %w", err)
			}

			if len(visit) == 0 {
				return fmt.Errorf("--visit is required (comma-separated IATA codes)")
			}

			// Normalize city codes.
			cities := make([]string, len(visit))
			for i, c := range visit {
				cities[i] = strings.ToUpper(strings.TrimSpace(c))
				if err := models.ValidateIATA(cities[i]); err != nil {
					return fmt.Errorf("invalid city %q: %w", c, err)
				}
			}

			// Parse dates: the departure, then the return if given, as
			// "start,end" or the flag twice. A departure alone (or "start,")
			// prices the flight home on it.
			var departDate, returnDate string
			if len(dates) > 0 {
				departDate = strings.TrimSpace(dates[0])
			}
			if len(dates) > 1 {
				returnDate = strings.TrimSpace(dates[1])
			}
			if departDate == "" || len(dates) > 2 {
				return fmt.Errorf("--dates takes the departure date and, optionally, the return date: --dates START, --dates START,END or --dates START --dates END (got %d values)", len(dates))
			}

			ctx, cancel := context.WithTimeout(cmd.Context(), searchctx.CommandLimit)
			defer cancel()

			targetCurrency = strings.ToUpper(strings.TrimSpace(targetCurrency))
			if (targetCurrency != "" || cmd.Flags().Changed("currency")) && !watch.IsValidCurrencyFormat(targetCurrency) {
				return fmt.Errorf("--currency %q is not a 3-letter currency code (e.g. EUR)", targetCurrency)
			}

			opts := trip.MultiCityOptions{
				DepartDate: departDate,
				ReturnDate: returnDate,
				Nights:     nights,
				Currency:   targetCurrency,
			}

			result, err := optimizeMultiCity(ctx, home, cities, opts)
			if err != nil {
				return err
			}

			// Cache for `trvl share --last`.
			save := func() {
				if result == nil || !result.Success {
					return
				}
				if n := len(result.Segments); n > 0 && len(nights) > 0 {
					returnDate = result.Segments[n-1].Date
				}
				saveLastSearch(&LastSearch{
					Command:        "multi-city",
					Origin:         home,
					Destination:    strings.Join(result.OptimalOrder, " -> "),
					DepartDate:     departDate,
					ReturnDate:     returnDate,
					FlightPrice:    result.TotalCost,
					FlightCurrency: result.Currency,
					TotalPrice:     result.TotalCost,
					TotalCurrency:  result.Currency,
				})
			}
			save()

			if formatOut == "json" {
				return models.FormatJSON(os.Stdout, result)
			}

			if err := printMultiCityTable(result); err != nil {
				return err
			}
			// A person watching gets Google's fares for the rest of the route,
			// one page at a time. A pipe or a file gets the one answer.
			if left := googleLegsLeft(result); left > 0 && stdoutIsTerminal() {
				addGoogleFares(cmd.Context(), result, left)
				save()
				return printMultiCityTable(result)
			}
			return nil
		},
	}

	cmd.Flags().StringSliceVar(&visit, "visit", nil, "Cities to visit (comma-separated IATA codes, e.g. BCN,ROM,PAR)")
	cmd.Flags().Var(&dates, "dates", "Travel dates as YYYY-MM-DD: START, START,END, or the flag twice (--dates START --dates END); the first flight on START, the flight home on END")
	cmd.Flags().IntSliceVar(&nights, "nights", nil, "Nights in each city, in the order of --visit (e.g. 3,2,2); default: spread evenly between the dates")
	cmd.Flags().StringVar(&formatOut, "format", "table", "Output format: table, json")
	cmd.Flags().StringVar(&targetCurrency, "currency", "", "Currency every leg is searched and priced in (e.g. EUR, USD); default: display currency preference, else EUR")

	_ = cmd.MarkFlagRequired("visit")
	_ = cmd.MarkFlagRequired("dates")

	cmd.ValidArgsFunction = airportCompletion

	return cmd
}

// Seams for a command's second Google pass; tests replace them.
var (
	// stdoutIsTerminal says whether a person reads this command's output.
	stdoutIsTerminal = func() bool { return term.IsTerminal(int(os.Stdout.Fd())) }
	googleLegsLeft   = (*trip.MultiCityResult).GoogleLegsLeft
	addGoogleFares   = func(ctx context.Context, r *trip.MultiCityResult, left int) {
		googlePass(ctx, left, "flights", func(ctx context.Context) { r.AddGoogleFares(ctx) })
	}
)

// googlePass runs ask, a second pass that needs left more Google pages for
// what, after a command has shown its first answer. Ctrl-C ends the
// pass, not the command: the fares found until then are shown and it exits 0.
func googlePass(ctx context.Context, left int, what string, ask func(context.Context)) {
	wait := time.Duration(left) * batchexec.GooglePageGap
	if left == 1 {
		what = strings.TrimSuffix(what, "s")
	}
	fmt.Printf("\nAsking Google Flights for %d more %s, one at a time: at least %d seconds. Ctrl-C stops and keeps the fares found so far.\n\n",
		left, what, int(wait.Seconds()))
	ctx, stop := signal.NotifyContext(ctx, os.Interrupt)
	defer stop()
	context.AfterFunc(ctx, stop) // a second Ctrl-C quits at once
	// The line above already says there is a wait.
	ctx = batchexec.WithPageWaitNotice(ctx, func(time.Duration) {})
	ctx, cancel := context.WithTimeout(ctx, wait+2*time.Minute)
	defer cancel()
	ask(ctx)
}

func printMultiCityTable(result *trip.MultiCityResult) error {
	if !result.Success {
		_, _ = fmt.Fprintf(os.Stderr, "Multi-city optimization failed: %s\n", result.Error)
		return nil
	}

	if len(result.UnpricedLegs) > 0 {
		fmt.Printf("This is the best among priced routes; no price for: %s\n\n", strings.Join(result.UnpricedLegs, ", "))
	}
	headline := "cheapest order"
	if len(result.UnpricedLegs) > 0 {
		headline = "best among priced orders"
	}
	fmt.Printf("Multi-city from %s: %s (%d orders priced)\n\n",
		result.HomeAirport, headline, result.Permutations)

	// Print route.
	route := append([]string{result.HomeAirport}, result.OptimalOrder...)
	route = append(route, result.HomeAirport)
	fmt.Printf("Route: %s\n\n", strings.Join(route, " -> "))
	for _, note := range result.Notes {
		fmt.Println(note)
	}
	if len(result.Notes) > 0 {
		fmt.Println()
	}

	// Print segments.
	headers := []string{"From", "To", "Date", "Price", "Source"}
	var rows [][]string
	for _, s := range result.Segments {
		fromName := models.LookupAirportName(s.From)
		toName := models.LookupAirportName(s.To)
		rows = append(rows, []string{
			fmt.Sprintf("%s (%s)", fromName, s.From),
			fmt.Sprintf("%s (%s)", toName, s.To),
			s.Date,
			formatPrice(s.Price, s.Currency),
			flightProviderLabel(models.FlightResult{Provider: s.Source}),
		})
	}

	rows = append(rows, []string{"", "", "", "", ""})
	rows = append(rows, []string{"Total", "", "", fmt.Sprintf("%s %.0f", result.Currency, result.TotalCost), ""})
	if result.Savings > 0 {
		rows = append(rows, []string{"Savings vs worst order", "", "", fmt.Sprintf("%s %.0f", result.Currency, result.Savings), ""})
	}

	models.FormatTable(os.Stdout, headers, rows)
	if len(result.GoogleNotAsked) > 0 {
		fmt.Printf("No Google Flights fare for: %s\n", strings.Join(result.GoogleNotAsked, ", "))
	}
	return nil
}
