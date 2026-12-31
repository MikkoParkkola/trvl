package main

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/MikkoParkkola/trvl/internal/ground"
	"github.com/MikkoParkkola/trvl/internal/models"
	"github.com/spf13/cobra"
)

func groundCmd() *cobra.Command {
	var (
		currency              string
		providers             string
		returnDate            string
		maxPrice              float64
		typeFilter            string
		allowBrowserFallbacks bool
	)

	cmd := &cobra.Command{
		Use:     "ground FROM TO DATE",
		Aliases: []string{"bus", "train"},
		Short:   "Search ground routes across API-first bus, train, and ferry providers",
		Long: `Search ground transport between two cities.

Uses API-first providers such as FlixBus, RegioJet, SNCF, Trainline, OBB,
DB, NS, VR, Tallink, DFDS, Viking Line, Eckerö Line, and Transitous.
Browser/curl-assisted fallbacks stay disabled unless you opt in.

trvl train shows trains only and trvl bus buses only, unless --type says otherwise.

FROM and TO are city names (e.g. "Prague", "Vienna", "Helsinki").
DATE is the departure date in YYYY-MM-DD format.

Examples:
  trvl ground Prague Vienna 2026-07-01
  trvl bus "Prague" "Krakow" 2026-07-01
  trvl train Prague Vienna 2026-07-01
  trvl ground Helsinki Tampere 2026-07-01 --provider flixbus
  trvl ground Prague Budapest 2026-07-01 --max-price 30`,
		Args: cobra.ExactArgs(3),
		RunE: func(cmd *cobra.Command, args []string) error {
			from, err := cityArg(args[0])
			if err != nil {
				return err
			}
			to, err := cityArg(args[1])
			if err != nil {
				return err
			}
			date := args[2]

			opts := ground.SearchOptions{
				Currency:              currency,
				ReturnDate:            returnDate,
				MaxPrice:              maxPrice,
				Type:                  groundType(cmd, typeFilter),
				NoCache:               noCache,
				AllowBrowserFallbacks: allowBrowserFallbacks,
			}
			if providers != "" {
				opts.Providers = strings.Split(providers, ",")
			}

			arrivalDates := models.DateRange{CheckIn: date, CheckOut: opts.ReturnDate}
			arrival, stopFacts := startArrivalFacts(cmd.Context(), to, arrivalDates)
			defer stopFacts()
			result, err := ground.SearchByName(cmd.Context(), from, to, date, opts)
			if err != nil {
				return err
			}

			// Cache best result for `trvl share --last`.
			if result != nil && result.Success && len(result.Routes) > 0 {
				r := result.Routes[0]
				saveLastSearch(&LastSearch{
					Command:        "ground",
					Origin:         from,
					Destination:    to,
					DepartDate:     date,
					FlightPrice:    r.Price,
					FlightCurrency: r.Currency,
					FlightAirline:  r.Provider,
					TotalPrice:     r.Price,
					TotalCurrency:  r.Currency,
				})
			}

			if format == "json" {
				// JSON parity with the text path: attach best-effort
				// destination intelligence for the arrival city.
				if result != nil {
					result.Destination = arrival()
				}
				return models.FormatJSON(os.Stdout, result)
			}

			if err := printGroundTable(cmd.Context(), currency, result); err != nil {
				return err
			}

			// Additive destination intelligence for the arrival city. to is
			// already a resolved city name. Best-effort: nil prints nothing.
			printDestinationFooter(arrival(), arrivalDates)

			if openFlag && result.Success && len(result.Routes) > 0 && result.Routes[0].BookingURL != "" {
				_ = openBrowser(result.Routes[0].BookingURL)
			}
			return nil
		},
	}

	cmd.Flags().StringVar(&currency, "currency", "", "Convert prices to this currency (e.g. EUR). Empty = provider default")
	cmd.Flags().StringVar(&providers, "provider", "", "Restrict to providers, comma-separated: "+strings.Join(ground.ValidProviderNames(), ", "))
	cmd.Flags().StringVar(&returnDate, "return", "", "Return date (YYYY-MM-DD) for a round-trip / return leg")
	cmd.Flags().Float64Var(&maxPrice, "max-price", 0, "Maximum price filter")
	cmd.Flags().StringVar(&typeFilter, "type", "", "Filter by type (bus, train, ferry)")
	cmd.Flags().BoolVar(&allowBrowserFallbacks, "allow-browser-fallbacks", false, "Allow browser/curl/cookie-assisted provider fallbacks")

	return cmd
}

// groundType is the kind of transport to show: what --type says, else what the
// command was called (trvl train, trvl bus), else every kind.
func groundType(cmd *cobra.Command, typeFlag string) string {
	if name := cmd.CalledAs(); typeFlag == "" && name != "ground" {
		return name
	}
	return typeFlag
}

func printGroundTable(ctx context.Context, targetCurrency string, result *models.GroundSearchResult) error {
	if !result.Success {
		if result.Error != "" {
			_, _ = fmt.Fprintf(os.Stderr, "No routes found: %s\n", result.Error)
		} else {
			_, _ = fmt.Fprintln(os.Stderr, "No routes found.")
		}
		printGroundNotes(result.ProviderStatuses)
		return nil
	}

	providerCount, provList, rows := prepareGroundRows(ctx, targetCurrency, result.Routes)
	plural := "providers"
	if providerCount == 1 {
		plural = "provider"
	}
	models.Banner(os.Stdout, "🚂", fmt.Sprintf("Ground Transport · %d %s", providerCount, plural),
		fmt.Sprintf("Found %d routes (%s)", result.Count, strings.Join(provList, ", ")))
	fmt.Println()

	headers := []string{"Price", "Duration", "Type", "Provider", "Transfers", "Departs", "Arrives", "Seats"}
	models.FormatTable(os.Stdout, headers, rows)

	if line := quickestLine(result.Routes); line != "" {
		fmt.Println(line)
	}

	for _, o := range result.Offers {
		fmt.Println(o.Line())
	}
	printGroundNotes(result.ProviderStatuses)
	return nil
}

// printGroundNotes prints the fix hint of every provider that answered with a
// caveat (a ProviderNotice), also when filters left no route to show, and of a
// provider that answered with nothing on file and a hint (Baolau's page link).
// A failed provider is named only when a browser would bring it back.
func printGroundNotes(statuses []models.ProviderStatus) {
	for _, st := range statuses {
		answered := st.Status == models.StatusOK || st.Status == models.StatusCheckedNoHit
		if st.FixHint == "" || (!answered && st.FixHintCode != models.FixHintNeedsBrowser) {
			continue
		}
		name := st.Name
		if name == "" {
			name = st.ID
		}
		fmt.Printf("Note: %s: %s\n", name, st.FixHint)
	}
}

func prepareGroundRows(ctx context.Context, targetCurrency string, routes []models.GroundRoute) (int, []string, [][]string) {
	if targetCurrency != "" {
		for i := range routes {
			r := &routes[i]
			if r.Currency != targetCurrency && r.Price > 0 {
				r.Currency = convertRoundedDisplayAmounts(
					ctx,
					r.Currency,
					targetCurrency,
					2,
					&r.Price,
					&r.PriceMax,
				)
			}
		}
	}

	providers := map[string]bool{}
	for _, r := range routes {
		providers[r.Provider] = true
	}
	provList := make([]string, 0, len(providers))
	for p := range providers {
		provList = append(provList, p)
	}

	rows := make([][]string, 0, len(routes))
	for _, r := range routes {
		// Only a live fare reads as a price; an estimate is marked as one and
		// a route without a fare shows a dash, never a 0 that reads as free.
		var price string
		switch {
		case r.Price <= 0 || r.PriceProvenance == models.PriceUnavailable:
			price = "—"
		case r.PriceProvenance == models.PriceLive:
			price = fmt.Sprintf("%s %.2f", r.Currency, r.Price)
			if r.PriceMax > 0 && r.PriceMax != r.Price {
				price = fmt.Sprintf("%s %.2f-%.2f", r.Currency, r.Price, r.PriceMax)
			}
		default:
			price = estimatedPrice(r.Currency, r.Price, r.PriceCheckedNote())
		}

		dur := formatDuration(r.Duration)
		transfers := "Direct"
		if r.Transfers > 0 {
			transfers = fmt.Sprintf("%d", r.Transfers)
		}
		if r.TransfersUnknown {
			transfers = "unknown"
		}

		depTime := formatGroundTime(r.Departure.Time)
		arrTime := formatGroundTime(r.Arrival.Time) + daysLater(r)

		seats := "-"
		if r.SeatsLeft != nil {
			seats = fmt.Sprintf("%d", *r.SeatsLeft)
			if *r.SeatsLeft <= 5 {
				seats = models.Red(seats + "!")
			}
		}

		rows = append(rows, []string{
			models.Green(price),
			dur,
			r.Type,
			r.Operators(),
			transfers,
			depTime,
			arrTime,
			seats,
		})
	}

	return len(providers), provList, rows
}

// daysLater marks an arrival on a later day, such as " +1".
func daysLater(r models.GroundRoute) string {
	from, to := r.Departure.Time, r.Arrival.Time
	if len(from) < 16 || len(to) < 16 {
		return ""
	}
	a, errA := time.Parse(time.DateOnly, from[:10])
	b, errB := time.Parse(time.DateOnly, to[:10])
	if errA != nil || errB != nil || !b.After(a) {
		return ""
	}
	return fmt.Sprintf(" +%d", int(b.Sub(a).Hours()/24))
}

// quickestLine names the quickest route when the table, which puts the cheapest
// first and routes without a fare last, does not open with it.
func quickestLine(routes []models.GroundRoute) string {
	best := -1
	for i, r := range routes {
		if r.Duration > 0 && (best < 0 || r.Duration < routes[best].Duration) {
			best = i
		}
	}
	if best <= 0 || routes[best].Duration == routes[0].Duration {
		return ""
	}
	r := routes[best]
	line := "Quickest"
	if r.Direction != "" {
		line += " " + r.Direction
	}
	line += fmt.Sprintf(": %s, %s", r.Type, formatDuration(r.Duration))
	if len(r.Departure.Time) >= 16 && len(r.Arrival.Time) >= 16 {
		line += fmt.Sprintf(", %s to %s%s", formatGroundTime(r.Departure.Time), formatGroundTime(r.Arrival.Time), daysLater(r))
	}
	line += " with " + r.Operators()
	if r.Price <= 0 || r.PriceProvenance == models.PriceUnavailable {
		line += " (trvl has no price for it)"
	}
	return line
}

func formatGroundTime(isoTime string) string {
	// Extract just the time portion from ISO 8601
	if len(isoTime) >= 16 {
		return isoTime[11:16] // HH:MM
	}
	return isoTime
}

// estimatedPrice renders an indicative fare such as "~€22 (est.)", or
// "~SEK 220 (est.)" for a currency without a common symbol. note follows
// "est." inside the brackets (the price check date, when known).
func estimatedPrice(currency string, amount float64, note string) string {
	symbols := map[string]string{"EUR": "€", "GBP": "£", "USD": "$"}
	if sym, ok := symbols[strings.ToUpper(currency)]; ok {
		return fmt.Sprintf("~%s%.0f (est.%s)", sym, amount, note)
	}
	return fmt.Sprintf("~%s %.0f (est.%s)", currency, amount, note)
}
