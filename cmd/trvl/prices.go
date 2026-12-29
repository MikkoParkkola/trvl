package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/MikkoParkkola/trvl/internal/booking"
	"github.com/MikkoParkkola/trvl/internal/hotelarb"
	"github.com/MikkoParkkola/trvl/internal/hotels"
	"github.com/MikkoParkkola/trvl/internal/models"
	"github.com/MikkoParkkola/trvl/internal/pricefeed"
	"github.com/MikkoParkkola/trvl/internal/pricesignal"
	"github.com/spf13/cobra"
)

func pricesCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "prices <hotel_id>",
		Short: "Look up booking prices for a specific hotel",
		Long: `Get prices from multiple booking providers for a specific hotel.

The hotel_id is a Google place ID (e.g. "/g/11b6d4_v_4") returned by the
hotels search command.

Examples:
  trvl prices "/g/11b6d4_v_4" --checkin 2026-06-15 --checkout 2026-06-18
  trvl prices "ChIJy7MSZP0LkkYRZw2dDekQP78" --checkin 2026-06-15 --checkout 2026-06-18 --format json`,
		Args: cobra.ExactArgs(1),
		RunE: runPrices,
	}

	cmd.Flags().String("checkin", "", "Check-in date (YYYY-MM-DD, required)")
	cmd.Flags().String("checkout", "", "Check-out date (YYYY-MM-DD, required)")
	cmd.Flags().String("currency", "", "Currency code (e.g. EUR, USD). Empty = API default")
	cmd.Flags().String("location", "", "City or hotel name hint for fallback when no booking partner prices found")
	addPartyFlags(cmd)

	_ = cmd.MarkFlagRequired("checkin")
	_ = cmd.MarkFlagRequired("checkout")

	cmd.AddCommand(pricesHoldCmd(), pricesRebookCmd())

	return cmd
}

func runPrices(cmd *cobra.Command, args []string) error {
	hotelID := args[0]

	checkin, _ := cmd.Flags().GetString("checkin")
	checkout, _ := cmd.Flags().GetString("checkout")
	currency, _ := cmd.Flags().GetString("currency")
	location, _ := cmd.Flags().GetString("location")
	format, _ := cmd.Flags().GetString("format")

	ctx, cancel := context.WithTimeout(cmd.Context(), 45*time.Second)
	defer cancel()

	party, err := readPartyFlags(cmd)
	if err != nil {
		return err
	}

	result, err := hotels.GetHotelPricesWithOpts(ctx, hotels.HotelPriceOpts{
		HotelID:      hotelID,
		CheckIn:      checkin,
		CheckOut:     checkout,
		Currency:     currency,
		Location:     location,
		Guests:       party.Guests,
		ChildrenAges: party.ChildrenAges,
		Rooms:        party.Rooms,
	})
	if err != nil {
		return fmt.Errorf("hotel prices: %w", err)
	}

	// MIK-6229/6232: price-position + booking-readiness via the shared pricefeed
	// (single source shared with the MCP path). Best-effort; never breaks a search.
	var pricePos *pricesignal.Position
	var readiness *booking.Verdict
	if result != nil && len(result.Providers) > 0 {
		pricePos = pricefeed.HotelPosition(hotelID, checkin, result)
		v := pricefeed.HotelPricesReadiness(hotelID, result.Providers)
		readiness = &v
	}

	if format == "json" {
		if pricePos != nil || readiness != nil {
			out := struct {
				*models.HotelPriceResult
				PricePosition    *pricesignal.Position `json:"price_position,omitempty"`
				BookingReadiness string                `json:"booking_readiness,omitempty"`
				ReadinessReasons []string              `json:"booking_readiness_reasons,omitempty"`
				// ReadinessCeiling is the best verdict this command can ever
				// return. Without it a consumer cannot tell a cautious property
				// from a capped path, because both print "caution".
				ReadinessCeiling string   `json:"booking_readiness_ceiling,omitempty"`
				CeilingReasons   []string `json:"booking_readiness_ceiling_reasons,omitempty"`
			}{HotelPriceResult: result, PricePosition: pricePos}
			if readiness != nil {
				out.BookingReadiness = string(readiness.Readiness)
				out.ReadinessReasons = readiness.Reasons
				if readiness.Capped() {
					out.ReadinessCeiling = string(readiness.Ceiling)
					out.CeilingReasons = readiness.CeilingReasons
				}
			}
			return models.FormatJSON(os.Stdout, out)
		}
		return models.FormatJSON(os.Stdout, result)
	}

	if err := formatPricesTable(result); err != nil {
		return err
	}
	printPricePosition(os.Stdout, pricePos)
	printReadiness(os.Stdout, readiness)
	return nil
}

// printReadiness writes the readiness verdict and, when the command could never
// have reached ready, the ceiling that explains why.
//
// It takes a writer so the rendered output can be asserted. The previous test for
// this read prices.go and grepped it for substrings, which cannot see how the two
// lines read together and so missed that they repeated each other.
func printReadiness(w io.Writer, readiness *booking.Verdict) {
	if readiness == nil {
		return
	}
	_, _ = fmt.Fprintf(w, "\nBooking readiness: %s — %s\n", readiness.Label(), readiness.Summary())
	if readiness.Capped() {
		// Say the ceiling out loud. Six properties all reading "caution" is
		// indistinguishable from six uncertain properties unless the output
		// admits this command cannot do better than caution for any of them.
		//
		// Summary() already names the unobtainable signals when there are no
		// ordinary findings to report, so naming them again here would print the
		// same phrase on two consecutive lines. This line adds what Summary
		// cannot: which verdict is the ceiling, and where to go for one that can
		// reach ready.
		_, _ = fmt.Fprintf(w, "  (%s is the best this command can report. Use `trvl rooms` for a room-level verdict that can reach ready.)\n",
			readiness.Ceiling)
	}
}

func formatPricesTable(result *models.HotelPriceResult) error {
	if len(result.Providers) == 0 {
		fmt.Println("No prices found.")
		return nil
	}

	fmt.Printf("Prices for hotel %s (%s to %s):\n\n", result.HotelID, result.CheckIn, result.CheckOut)
	if result.Party != nil {
		fmt.Printf("Priced for: %s\n\n", result.Party)
	}
	if result.Notice != "" {
		fmt.Printf("Notice: %s\n\n", result.Notice)
	}

	headers := []string{"Provider", "Price", "Currency", "Provider relationship", "Link"}
	rows := make([][]string, 0, len(result.Providers))
	anyExpiring := false
	for _, p := range result.Providers {
		relationship := "not established"
		if p.Official {
			relationship = "official property site"
		}
		link := "-"
		switch p.LinkDurability {
		case "expiring":
			link = "⚠ expiring"
			anyExpiring = true
		case "stable":
			link = "stable"
		}
		rows = append(rows, []string{
			p.Provider,
			fmt.Sprintf("%.2f", p.Price),
			p.Currency,
			relationship,
			link,
		})
	}

	models.FormatTable(os.Stdout, headers, rows)

	if anyExpiring {
		fmt.Printf("\n⚠ \"expiring\" links are Google ad-click redirects that work now but can die within a day or two — book promptly, or use the durable link below.\n")
	}
	if result.BookingFallbackURL != "" {
		fmt.Printf("\nDurable link (lands on the right property + dates, won't 404): %s\n", result.BookingFallbackURL)
	}
	if result.TouristTaxNote != "" {
		fmt.Printf("\nNote: %s\n", result.TouristTaxNote)
	}
	return nil
}

func pricesHoldCmd() *cobra.Command {
	var (
		name       string
		location   string
		checkIn    string
		checkOut   string
		price      float64
		currency   string
		provider   string
		refundable bool
		guests     int
		bookingURL string
		notes      string
	)

	cmd := &cobra.Command{
		Use:   "hold <hotel_id>",
		Short: "Save an active hotel reservation for re-book checks",
		Long: `Save an existing refundable hotel reservation to ~/.trvl/active_holds.json.

The saved hold can later be checked with:
  trvl prices rebook <hold_id>`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			store, err := hotelarb.DefaultHoldStore()
			if err != nil {
				return err
			}
			if _, err := store.Load(); err != nil {
				return err
			}
			hotelID := args[0]
			hotelName := strings.TrimSpace(name)
			if hotelName == "" {
				hotelName = hotelID
			}
			id, err := store.Add(hotelarb.Hold{
				HotelID:       hotelID,
				HotelName:     hotelName,
				Location:      location,
				CheckIn:       checkIn,
				CheckOut:      checkOut,
				Guests:        guests,
				Provider:      provider,
				OriginalPrice: price,
				Currency:      strings.ToUpper(currency),
				Refundable:    refundable,
				BookingURL:    bookingURL,
				Notes:         notes,
			})
			if err != nil {
				return fmt.Errorf("save hold: %w", err)
			}
			fmt.Printf("Saved hotel hold %s: %s (%s to %s) at %.0f %s\n",
				id, hotelName, checkIn, checkOut, price, strings.ToUpper(currency))
			return nil
		},
	}

	cmd.Flags().StringVar(&name, "name", "", "Hotel name (defaults to hotel_id)")
	cmd.Flags().StringVar(&location, "location", "", "City or location for fallback searches")
	cmd.Flags().StringVar(&checkIn, "checkin", "", "Check-in date (YYYY-MM-DD, required)")
	cmd.Flags().StringVar(&checkOut, "checkout", "", "Check-out date (YYYY-MM-DD, required)")
	cmd.Flags().Float64Var(&price, "price", 0, "What the reservation costs for the whole stay (required)")
	cmd.Flags().StringVar(&currency, "currency", "USD", "Currency code for the held price")
	cmd.Flags().StringVar(&provider, "provider", "", "Original booking provider")
	cmd.Flags().BoolVar(&refundable, "refundable", false, "Reservation can be cancelled/re-booked without penalty")
	cmd.Flags().IntVar(&guests, "guests", 2, "Number of guests")
	cmd.Flags().StringVar(&bookingURL, "booking-url", "", "Original booking URL")
	cmd.Flags().StringVar(&notes, "notes", "", "Free-form notes about cancellation deadline or room type")
	_ = cmd.MarkFlagRequired("checkin")
	_ = cmd.MarkFlagRequired("checkout")
	_ = cmd.MarkFlagRequired("price")
	return cmd
}

func pricesRebookCmd() *cobra.Command {
	var (
		minSavings      float64
		currentPrice    float64
		currentCurrency string
		currentProvider string
		currentURL      string
	)

	cmd := &cobra.Command{
		Use:   "rebook <hold_id>",
		Short: "Check whether a hotel you booked costs less now",
		Long: `Look up what the stay of a saved hold costs now and compare it with what you
paid, both for the whole stay. trvl does not know which room you booked, so a
lower price may be for another room or other terms: compare them before you
change anything. trvl never cancels or books for you.`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			store, err := hotelarb.DefaultHoldStore()
			if err != nil {
				return err
			}
			if _, err := store.Load(); err != nil {
				return err
			}
			hold, ok := store.Get(args[0])
			if !ok {
				return fmt.Errorf("hold %s not found", args[0])
			}

			quote := hotelarb.PriceQuote{
				Price:      currentPrice,
				Currency:   strings.ToUpper(currentCurrency),
				Provider:   currentProvider,
				BookingURL: currentURL,
				CheckedAt:  time.Now().UTC(),
			}
			if quote.Price <= 0 {
				ctx, cancel := context.WithTimeout(cmd.Context(), 30*time.Second)
				defer cancel()
				quote, err = fetchHoldCurrentQuote(ctx, hold)
				if err != nil {
					return err
				}
			}

			// A price in another currency is not comparable, so it is not
			// saved as the last one seen either.
			if !strings.EqualFold(quote.Currency, hold.Currency) {
				return fmt.Errorf("the hold is in %s and the current price in %s; give a price in %s", hold.Currency, quote.Currency, hold.Currency)
			}

			decision := hotelarb.EvaluateRebook(hold, quote, hotelarb.RebookOptions{MinSavings: minSavings})
			hold.LastSeenPrice = quote.Price
			hold.LastSeenAt = quote.CheckedAt
			if err := store.Update(hold); err != nil {
				return fmt.Errorf("update hold: %w", err)
			}
			if format == "json" {
				return models.FormatJSON(os.Stdout, decision)
			}
			printRebookDecision(decision)
			return nil
		},
	}

	cmd.Flags().Float64Var(&minSavings, "min-savings", 0, "Smallest price difference that calls for a check")
	cmd.Flags().Float64Var(&currentPrice, "current-price", 0, "Use this current price for the whole stay instead of fetching live prices")
	cmd.Flags().StringVar(&currentCurrency, "currency", "", "Currency for --current-price; defaults to the hold currency")
	cmd.Flags().StringVar(&currentProvider, "provider", "manual", "Provider label for --current-price")
	cmd.Flags().StringVar(&currentURL, "booking-url", "", "Booking URL for the current lower-price quote")
	return cmd
}

func fetchHoldCurrentQuote(ctx context.Context, hold hotelarb.Hold) (hotelarb.PriceQuote, error) {
	if hold.HotelID == "" {
		return hotelarb.PriceQuote{}, fmt.Errorf("hold has no hotel_id; pass --current-price for a manual re-book check")
	}
	result, err := hotels.GetHotelPricesWithOpts(ctx, hotels.HotelPriceOpts{
		HotelID: hold.HotelID, CheckIn: hold.CheckIn, CheckOut: hold.CheckOut, Currency: hold.Currency, Guests: hold.Guests,
	})
	if err != nil {
		return hotelarb.PriceQuote{}, fmt.Errorf("hotel prices: %w", err)
	}
	if len(result.Providers) == 0 {
		return hotelarb.PriceQuote{}, fmt.Errorf("no current provider prices found for hold %s", hold.ID)
	}
	quote, ok := cheapestStay(result.Providers, hold)
	if !ok {
		return hotelarb.PriceQuote{}, fmt.Errorf("no current price for the whole stay found for hold %s; pass --current-price", hold.ID)
	}
	return quote, nil
}

// cheapestStay returns the lowest price for the whole stay, the unit a hold
// is saved in. It leaves out a price in another currency, and one that says
// neither what a night nor what the stay costs.
func cheapestStay(providers []models.ProviderPrice, hold hotelarb.Hold) (hotelarb.PriceQuote, bool) {
	in, _ := time.Parse(time.DateOnly, hold.CheckIn)
	out, _ := time.Parse(time.DateOnly, hold.CheckOut)
	nights := out.Sub(in).Hours() / 24 // both are UTC midnights
	best := hotelarb.PriceQuote{CheckedAt: time.Now().UTC()}
	for _, p := range providers {
		total := p.TotalPrice
		if total <= 0 {
			total = p.NightlyPrice * nights
		}
		if total > 0 && strings.EqualFold(p.Currency, hold.Currency) && (best.Price == 0 || total < best.Price) {
			best.Price, best.Currency, best.Provider = total, p.Currency, p.Provider
		}
	}
	return best, best.Price > 0
}

func printRebookDecision(decision hotelarb.RebookDecision) {
	status := "HOLD"
	if decision.Action == hotelarb.ActionCheckLowerPrice {
		status = "CHEAPER, CHECK THE ROOM"
	}
	fmt.Printf("%s  %s\n", status, decision.HotelName)
	fmt.Printf("  Held:    %.0f %s\n", decision.OriginalPrice, decision.Currency)
	fmt.Printf("  Current: %.0f %s", decision.CurrentPrice, decision.Currency)
	if decision.Provider != "" {
		fmt.Printf(" via %s", decision.Provider)
	}
	fmt.Println()
	if decision.Savings > 0 {
		fmt.Printf("  Lower by: %.0f %s (%.1f%%)\n", decision.Savings, decision.Currency, decision.SavingsPercent)
	}
	if decision.ManualConfirmRequired {
		fmt.Println("  Manual confirmation required before cancelling the existing reservation.")
	}
	if decision.BookingURL != "" {
		fmt.Printf("  Book: %s\n", decision.BookingURL)
	}
	if decision.Reason != "" {
		models.Summary(os.Stdout, decision.Reason)
	}
}
