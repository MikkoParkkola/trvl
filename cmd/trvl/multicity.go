package main

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/MikkoParkkola/trvl/internal/models"
	"github.com/MikkoParkkola/trvl/internal/trip"
	"github.com/MikkoParkkola/trvl/internal/watch"
	"github.com/spf13/cobra"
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
	)

	cmd := &cobra.Command{
		Use:   "multi-city HOME",
		Short: "Optimize routing order for a multi-city trip",
		Long: `Find the cheapest order to visit multiple cities.

HOME is your home IATA airport code (e.g. HEL, JFK).
The optimizer tries all permutations of the visit order to find
the route with the lowest total flight cost.

Maximum 6 cities (6! = 720 permutations).

Examples:
  trvl multi-city HEL --visit BCN,ROM,PAR --dates 2026-07-01,2026-07-21
  trvl multi-city JFK --visit LHR,CDG,FCO,BCN --dates 2026-08-01,2026-08-21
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

			ctx, cancel := context.WithTimeout(cmd.Context(), 120*time.Second)
			defer cancel()

			targetCurrency = strings.ToUpper(strings.TrimSpace(targetCurrency))
			if (targetCurrency != "" || cmd.Flags().Changed("currency")) && !watch.IsValidCurrencyFormat(targetCurrency) {
				return fmt.Errorf("--currency %q is not a 3-letter currency code (e.g. EUR)", targetCurrency)
			}

			opts := trip.MultiCityOptions{
				DepartDate: departDate,
				ReturnDate: returnDate,
				Currency:   targetCurrency,
			}

			result, err := optimizeMultiCity(ctx, home, cities, opts)
			if err != nil {
				return err
			}

			// Cache for `trvl share --last`.
			if result != nil && result.Success {
				dest := strings.Join(result.OptimalOrder, " -> ")
				saveLastSearch(&LastSearch{
					Command:        "multi-city",
					Origin:         home,
					Destination:    dest,
					DepartDate:     departDate,
					ReturnDate:     returnDate,
					FlightPrice:    result.TotalCost,
					FlightCurrency: result.Currency,
					TotalPrice:     result.TotalCost,
					TotalCurrency:  result.Currency,
				})
			}

			if formatOut == "json" {
				return models.FormatJSON(os.Stdout, result)
			}

			return printMultiCityTable(result)
		},
	}

	cmd.Flags().StringSliceVar(&visit, "visit", nil, "Cities to visit (comma-separated IATA codes, e.g. BCN,ROM,PAR)")
	cmd.Flags().Var(&dates, "dates", "Travel dates as YYYY-MM-DD: START, START,END, or the flag twice (--dates START --dates END); every leg on START, the flight home on END (or START when no END)")
	cmd.Flags().StringVar(&formatOut, "format", "table", "Output format: table, json")
	cmd.Flags().StringVar(&targetCurrency, "currency", "", "Currency every leg is searched and priced in (e.g. EUR, USD); default: display currency preference, else EUR")

	_ = cmd.MarkFlagRequired("visit")
	_ = cmd.MarkFlagRequired("dates")

	cmd.ValidArgsFunction = airportCompletion

	return cmd
}

func printMultiCityTable(result *trip.MultiCityResult) error {
	if !result.Success {
		_, _ = fmt.Fprintf(os.Stderr, "Multi-city optimization failed: %s\n", result.Error)
		return nil
	}

	if len(result.UnpricedLegs) > 0 {
		fmt.Printf("This is the best among priced routes; no price for: %s\n\n", strings.Join(result.UnpricedLegs, ", "))
	}
	headline := "optimal order found"
	if len(result.UnpricedLegs) > 0 {
		headline = "best among priced orders"
	}
	fmt.Printf("Multi-city from %s: %s (%d permutations checked)\n\n",
		result.HomeAirport, headline, result.Permutations)

	// Print route.
	route := append([]string{result.HomeAirport}, result.OptimalOrder...)
	route = append(route, result.HomeAirport)
	fmt.Printf("Route: %s\n\n", strings.Join(route, " -> "))

	// Print segments.
	headers := []string{"From", "To", "Date", "Price"}
	var rows [][]string
	for _, s := range result.Segments {
		fromName := models.LookupAirportName(s.From)
		toName := models.LookupAirportName(s.To)
		rows = append(rows, []string{
			fmt.Sprintf("%s (%s)", fromName, s.From),
			fmt.Sprintf("%s (%s)", toName, s.To),
			s.Date,
			formatPrice(s.Price, s.Currency),
		})
	}

	rows = append(rows, []string{"", "", "", ""})
	rows = append(rows, []string{"Total", "", "", fmt.Sprintf("%s %.0f", result.Currency, result.TotalCost)})
	if result.Savings > 0 {
		rows = append(rows, []string{"Savings vs worst order", "", "", fmt.Sprintf("%s %.0f", result.Currency, result.Savings)})
	}

	models.FormatTable(os.Stdout, headers, rows)
	return nil
}
