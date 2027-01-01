package main

import (
	"context"
	"fmt"
	"io"
	"math"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/MikkoParkkola/trvl/internal/destinations"
	"github.com/MikkoParkkola/trvl/internal/hacks"
	"github.com/MikkoParkkola/trvl/internal/hotels"
	"github.com/MikkoParkkola/trvl/internal/models"
	"github.com/MikkoParkkola/trvl/internal/preferences"
	"github.com/MikkoParkkola/trvl/internal/providers"
	"github.com/MikkoParkkola/trvl/internal/scoring"
	"github.com/spf13/cobra"
	"golang.org/x/term"
)

func hotelsCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "hotels <location>",
		Short: "Search hotels by location",
		Long: `Search Google Hotels for a given location (city, address, or landmark).

Examples:
  trvl hotels "Helsinki" --checkin 2026-06-15 --checkout 2026-06-18
  trvl hotels "Tokyo" --checkin 2026-06-15 --checkout 2026-06-18 --guests 2 --stars 4
  trvl hotels "Paris" --checkin 2026-06-15 --checkout 2026-06-18 --format json`,
		Args: cobra.ExactArgs(1),
		RunE: runHotels,
	}

	cmd.Flags().String("checkin", "", "Check-in date (YYYY-MM-DD, required)")
	cmd.Flags().String("checkout", "", "Check-out date (YYYY-MM-DD, required)")
	cmd.Flags().Int("guests", 2, "Number of guests in the whole party, children included")
	cmd.Flags().Int("children", 0, "Number of children in the party (excludes adults-only properties when > 0)")
	_ = cmd.Flags().MarkHidden("children") // --children-ages says the same and carries the ages
	addPartyFlags(cmd)
	cmd.Flags().Int("stars", 0, "Minimum star rating (0=any, 2-5)")
	cmd.Flags().String("sort", "cheapest", "Sort by: cheapest, rating, distance, stars")
	cmd.Flags().String("currency", "", "Target currency (e.g. EUR, USD). Empty = API default. Passed to Google if supported, otherwise converted")
	cmd.Flags().Float64("min-price", 0, "Minimum price per night")
	cmd.Flags().Float64("max-price", 0, "Maximum price per night")
	cmd.Flags().Float64("min-rating", 0, "Minimum guest rating on 0-10 scale (e.g. 8.0)")
	cmd.Flags().Float64("max-distance", hotels.DefaultMaxDistanceKm, "Maximum distance from city center in km (0 = no limit)")
	cmd.Flags().String("amenities", "", "Filter by amenities (comma-separated, e.g. pool,wifi,breakfast)")
	cmd.Flags().Bool("free-cancellation", false, "Only show hotels with free cancellation")
	cmd.Flags().String("property-type", "", "Property type: hotel, apartment, hostel, resort, bnb, villa. Filters the merged results by exact match (vacation_rental is its own type, so Airbnb listings do not match apartment); results with no inferred type pass unless --unverified drop")
	cmd.Flags().String("brand", "", "Filter by hotel brand/chain name (e.g. hilton, marriott)")
	cmd.Flags().Bool("eco-certified", false, "Only show eco-certified/sustainable hotels")
	cmd.Flags().Int("min-bedrooms", 0, "Minimum bedrooms (Airbnb)")
	cmd.Flags().Int("min-bathrooms", 0, "Minimum bathrooms (Airbnb)")
	cmd.Flags().Int("min-beds", 0, "Minimum beds (Airbnb)")
	cmd.Flags().String("room-type", "", "Room type: entire_home, private_room, shared_room, hotel_room (Airbnb)")
	cmd.Flags().Bool("superhost", false, "Only show Superhost listings (Airbnb)")
	cmd.Flags().Bool("instant-book", false, "Only show instant-bookable listings (Airbnb)")
	cmd.Flags().Int("max-distance-m", 0, "Maximum distance from city center in meters (Booking)")
	cmd.Flags().Bool("sustainable", false, "Only show eco/sustainable properties (Booking)")
	cmd.Flags().Bool("meal-plan", false, "Only show properties with breakfast/meals included (Booking)")
	cmd.Flags().Bool("include-sold-out", false, "Include sold-out properties (Booking)")
	cmd.Flags().Bool("enrich-rooms", true, "Look up real room prices for the top 5 results that have a Booking.com page, or for any of them with a SerpAPI key; verified room prices lead the ranking. Stops 9 seconds into the search.")
	cmd.Flags().Bool("explain", false, "Show per-factor profile match breakdown for each result")
	cmd.Flags().String("unverified", "keep", "What --stars and --property-type do with results that report no star rating or no property type: keep (default) or drop. Property types match exactly (vacation_rental is its own type, so Airbnb listings do not match apartment)")
	cmd.Flags().String("provider", "", "Restrict to sources, comma-separated ids (e.g. google_hotels,booking,trivago,agoda; an unknown id lists the valid ones). Empty = every source")
	cmd.Flags().Duration("provider-timeout", 0, "Time budget per source (e.g. 8s). 0 = TRVL_PROVIDER_TIMEOUT if set, else 8s; Google Hotels gets 12s, or longer while no other source has hotels. A set timeout also bounds Google Hotels. A --provider list skips room enrichment")
	cmd.Flags().Bool("stealth", false, "Opt in to authorized first-party stealth access (Chrome HTTP/2 fingerprint) for the hotel fetch. Default off. Scope-fenced: activates ONLY for hosts on the operator allowlist TRVL_STEALTH_ALLOWLIST (comma-separated; empty = never). Fail-safe: a non-allowlisted host runs the normal path. Using stealth against sites that prohibit automated access is the operator's responsibility.")

	_ = cmd.MarkFlagRequired("checkin")
	_ = cmd.MarkFlagRequired("checkout")

	return cmd
}

// initProviderRuntime wires external provider configs (Booking, Airbnb, etc.)
// into the hotel search pipeline. Safe to call multiple times; executes once.
var initProviderRuntime = sync.OnceFunc(func() {
	reg, err := providers.NewRegistry()
	if err != nil {
		return
	}
	// Installed even with nothing enabled yet, so a yes to the Airbnb offer on
	// a clean install reaches the search it was asked in (#912).
	hotelProviderRegistry = reg
	hotels.SetExternalProviderRuntime(providers.NewRuntime(reg))
})

// hotelProviderRegistry backs the hotel runtime; the Airbnb offer answers
// through it so a yes applies to the same search.
var hotelProviderRegistry *providers.Registry

func runHotels(cmd *cobra.Command, args []string) error {
	unverifiedStr, _ := cmd.Flags().GetString("unverified")
	unverified, err := hotels.ParseUnverified(unverifiedStr)
	if err != nil {
		return err
	}
	providerStr, _ := cmd.Flags().GetString("provider")
	providerList, err := hotels.ParseHotelProviders(providerStr)
	if err != nil {
		return err
	}
	providerTimeout, _ := cmd.Flags().GetDuration("provider-timeout")
	if providerTimeout < 0 {
		return fmt.Errorf("--provider-timeout must not be negative")
	}

	location, err := cityArg(args[0])
	if err != nil {
		return err
	}

	initProviderRuntime()

	checkin, _ := cmd.Flags().GetString("checkin")
	checkout, _ := cmd.Flags().GetString("checkout")
	party, err := readPartyFlags(cmd)
	if err != nil {
		return err
	}
	guests := party.Guests
	children, _ := cmd.Flags().GetInt("children")
	if len(party.ChildrenAges) > 0 && children == 0 {
		children = len(party.ChildrenAges)
	}
	stars, _ := cmd.Flags().GetInt("stars")
	sortBy, _ := cmd.Flags().GetString("sort")
	currency, _ := cmd.Flags().GetString("currency")
	format, _ := cmd.Flags().GetString("format")
	minPrice, _ := cmd.Flags().GetFloat64("min-price")
	maxPrice, _ := cmd.Flags().GetFloat64("max-price")
	minRating, _ := cmd.Flags().GetFloat64("min-rating")
	maxDistance, _ := cmd.Flags().GetFloat64("max-distance")
	amenitiesStr, _ := cmd.Flags().GetString("amenities")
	freeCancellation, _ := cmd.Flags().GetBool("free-cancellation")
	propertyType, _ := cmd.Flags().GetString("property-type")
	brand, _ := cmd.Flags().GetString("brand")
	ecoCertified, _ := cmd.Flags().GetBool("eco-certified")
	minBedrooms, _ := cmd.Flags().GetInt("min-bedrooms")
	minBathrooms, _ := cmd.Flags().GetInt("min-bathrooms")
	minBeds, _ := cmd.Flags().GetInt("min-beds")
	roomType, _ := cmd.Flags().GetString("room-type")
	superhost, _ := cmd.Flags().GetBool("superhost")
	instantBook, _ := cmd.Flags().GetBool("instant-book")
	maxDistanceM, _ := cmd.Flags().GetInt("max-distance-m")
	sustainable, _ := cmd.Flags().GetBool("sustainable")
	mealPlan, _ := cmd.Flags().GetBool("meal-plan")
	includeSoldOut, _ := cmd.Flags().GetBool("include-sold-out")
	enrichRooms, _ := cmd.Flags().GetBool("enrich-rooms")
	explain, _ := cmd.Flags().GetBool("explain")
	stealth, _ := cmd.Flags().GetBool("stealth")

	if err := validateCLIDateRange(checkin, checkout); err != nil {
		return err
	}
	// Offer Airbnb only once the input is valid and a search will run (#912).
	// Ask only a person at a terminal; piped or scripted runs get a hint.
	atTerminal := term.IsTerminal(int(os.Stdin.Fd())) && term.IsTerminal(int(os.Stdout.Fd())) && term.IsTerminal(int(os.Stderr.Fd()))
	atTerminal = atTerminal && format != "json" // machine-readable output never prompts
	if hint := offerAirbnb(hotelProviderRegistry, os.Stdin, os.Stderr, atTerminal); hint != "" {
		defer func() { _, _ = fmt.Fprintln(os.Stderr, hint) }()
	}

	ctx, cancel := context.WithTimeout(cmd.Context(), 60*time.Second)
	defer cancel()
	ctx = providers.WithInteractive(ctx) // allow browser escape hatch for WAF challenges

	// Load preferences and apply defaults where flags weren't explicitly set.
	prefs, _ := preferences.Load() // non-fatal; nil prefs means no defaults applied

	if currency == "" && prefs != nil {
		currency = prefs.DisplayCurrency
	}

	// Parse amenities filter: comma-separated, trimmed, lowercased.
	var amenities []string
	if amenitiesStr != "" {
		for _, a := range strings.Split(amenitiesStr, ",") {
			a = strings.ToLower(strings.TrimSpace(a))
			if a != "" {
				amenities = append(amenities, a)
			}
		}
	}

	opts := hotels.HotelSearchOptions{
		CheckIn:            checkin,
		StayTerm:           hotels.StayAuto, // a month or more also lists monthly rentals (#802)
		CheckOut:           checkout,
		Guests:             guests,
		ChildrenAges:       party.ChildrenAges,
		Rooms:              party.Rooms,
		Stars:              stars,
		Sort:               sortBy,
		Currency:           currency,
		MinPrice:           minPrice,
		MaxPrice:           maxPrice,
		MinRating:          minRating,
		MaxDistanceKm:      maxDistance,
		Amenities:          amenities,
		FreeCancellation:   freeCancellation,
		PropertyType:       propertyType,
		PropertyTypeFilter: propertyType,
		Brand:              brand,
		EcoCertified:       ecoCertified,
		MinBedrooms:        minBedrooms,
		MinBathrooms:       minBathrooms,
		MinBeds:            minBeds,
		RoomType:           roomType,
		Superhost:          superhost,
		InstantBook:        instantBook,
		MaxDistanceM:       maxDistanceM,
		Sustainable:        sustainable,
		MealPlan:           mealPlan,
		IncludeSoldOut:     includeSoldOut,
		EnrichRooms:        enrichRooms,
		Stealth:            stealth,
		Unverified:         unverified,
		Providers:          providerList,
		ProviderTimeout:    providerTimeout,
	}

	// Apply preference-based filters (only when not already set via flags).
	// Mirrors the MCP surface (mcp/tools_hotels buildHotelSearchRequest) so a
	// user preference like BudgetPerNightMax constrains BOTH surfaces, not just
	// MCP — the CLI previously ignored the budget preference entirely.
	if prefs != nil {
		if opts.Stars == 0 && prefs.MinHotelStars > 0 {
			opts.Stars = prefs.MinHotelStars
		}
		if opts.MinRating == 0 && prefs.MinHotelRating > 0 {
			opts.MinRating = prefs.MinHotelRating
		}
		if opts.MaxPrice == 0 && prefs.BudgetPerNightMax > 0 {
			opts.MaxPrice = prefs.BudgetPerNightMax
		}
		if opts.MinPrice == 0 && prefs.BudgetPerNightMin > 0 {
			opts.MinPrice = prefs.BudgetPerNightMin
		}
	}

	stay := models.DateRange{CheckIn: checkin, CheckOut: checkout}
	facts, stopFacts := startArrivalFacts(ctx, location, stay)
	defer stopFacts()
	result, err := hotels.SearchHotels(ctx, location, opts)
	if err == nil && prefs != nil {
		result.Hotels = preferences.FilterHotels(result.Hotels, location, prefs)
		result.Count = len(result.Hotels)
	}
	if err != nil {
		return fmt.Errorf("hotel search: %w", err)
	}

	// When the party includes children, never surface adults-only properties.
	// Shared with the MCP surface via hotels.ApplySharedHotelPolicy so both
	// behave identically.
	if children > 0 && result != nil {
		hidden := hotels.ApplySharedHotelPolicy(result, true)
		if hidden > 0 {
			plural := "property"
			if hidden != 1 {
				plural = "properties"
			}
			note := fmt.Sprintf("Note: %d adults-only %s hidden (party includes children).\n", hidden, plural)
			if format == "json" {
				// stdout carries the JSON document alone.
				fmt.Fprint(os.Stderr, note)
			} else {
				fmt.Print(note)
			}
		}
	}

	// Cache best result for `trvl share --last`. The share card reads the price
	// as the stay's hotel price, so a monthly rent is never cached (#802).
	if h, ok := firstNightlyHotel(result); ok {
		saveLastSearch(&LastSearch{
			Command:       "hotels",
			Destination:   location,
			DepartDate:    checkin,
			ReturnDate:    checkout,
			HotelPrice:    h.Price,
			HotelCurrency: h.Currency,
			HotelName:     h.Name,
			TotalPrice:    h.Price,
			TotalCurrency: h.Currency,
		})
	}

	if format == "json" {
		// JSON parity with the text path: attach best-effort destination
		// intelligence so machine consumers get the same enrichment.
		if result != nil {
			result.Destination = facts()
		}
		return models.FormatJSON(os.Stdout, result)
	}

	if err := formatHotelsTable(cmd.Context(), currency, location, result, explain); err != nil {
		return err
	}

	// Additive destination intelligence beneath the results — weather, safety,
	// holidays during the stay, currency. Best-effort: nil prints nothing.
	printDestinationFooter(facts(), stay)

	if openFlag && len(result.Hotels) > 0 && result.Hotels[0].BookingURL != "" {
		_ = openBrowser(result.Hotels[0].BookingURL)
	}

	// Auto-trigger: if the stay is >= 4 nights, silently check for an
	// accommodation split and print a tip when one is found.
	maybeShowAccomHackTip(cmd.Context(), location, checkin, checkout, currency, guests)
	return nil
}

func formatHotelsTable(ctx context.Context, targetCurrency, location string, result *models.HotelSearchResult, explain bool) error {
	if len(result.Hotels) == 0 {
		fmt.Println(hotelsEmptyMessage(result))
		return nil
	}

	summary := fmt.Sprintf("Found %d hotels", result.Count)
	if result.TotalAvailable > result.Count {
		summary = fmt.Sprintf("Showing %d of %d hotels", result.Count, result.TotalAvailable)
	}
	models.Banner(os.Stdout, "🏨", "Hotels", summary)
	if note := hotelsFartherNote(result); note != "" {
		fmt.Println(note)
	}
	if note := hotelsOmissionNotes(result); note != "" {
		fmt.Println(note)
	}
	fmt.Println()

	// Convert prices if --currency specified and differs from API result.
	if targetCurrency != "" && len(result.Hotels) > 0 && result.Hotels[0].Currency != targetCurrency {
		for i := range result.Hotels {
			if result.Hotels[i].Price > 0 && result.Hotels[i].Currency != targetCurrency {
				converted, cur := destinations.ConvertCurrency(ctx, result.Hotels[i].Price, result.Hotels[i].Currency, targetCurrency)
				if cur != result.Hotels[i].Currency && result.Hotels[i].NightlyEquivalent > 0 {
					result.Hotels[i].NightlyEquivalent = math.Round(result.Hotels[i].NightlyEquivalent*converted/result.Hotels[i].Price*100) / 100
				}
				result.Hotels[i].Price = math.Round(converted)
				result.Hotels[i].Currency = cur
			}
		}
	}

	showSources := false
	for _, h := range result.Hotels {
		if sources := hotelSourceLabels(h); sources != "" && sources != "Google" {
			showSources = true
			break
		}
	}

	showSavings := false
	for _, h := range result.Hotels {
		if h.Savings > 0 {
			showSavings = true
			break
		}
	}

	headers := []string{"#", "Name", "Stars", "Rating", "Reviews", "Price"}
	if showSources {
		headers = append(headers, "Sources")
	}
	if showSavings {
		headers = append(headers, "Savings")
	}
	headers = append(headers, "Amenities")
	rows := make([][]string, 0, len(result.Hotels))
	var prices priceScale

	for _, h := range result.Hotels {
		prices = prices.With(hotelScalePrice(h))
	}
	for i, h := range result.Hotels {
		starsStr := ""
		if h.Stars > 0 {
			starsStr = fmt.Sprintf("%d", h.Stars)
		}
		ratingStr := ""
		if h.Rating > 0 {
			ratingStr = fmt.Sprintf("%.1f", h.Rating)
		}
		reviewsStr := ""
		if h.ReviewCount > 0 {
			reviewsStr = fmt.Sprintf("%d", h.ReviewCount)
		}
		priceStr := ""
		if label, ok := hotels.MonthlyPriceLabel(h); ok {
			priceStr = prices.Apply(hotelScalePrice(h), label)
		} else if h.Price > 0 {
			priceStr = prices.Apply(h.Price, fmt.Sprintf("%.0f %s", h.Price, h.Currency))
		}
		amenStr := strings.Join(h.Amenities, ", ")
		if h.AdultsOnly {
			if amenStr != "" {
				amenStr = "adults-only, " + amenStr
			} else {
				amenStr = "adults-only"
			}
		}
		if len(amenStr) > 40 {
			amenStr = amenStr[:37] + "..."
		}
		row := []string{fmt.Sprintf("%d", i+1), h.Name, starsStr, colorizeRating(h.Rating, ratingStr), reviewsStr, priceStr}
		if showSources {
			row = append(row, hotelSourceLabels(h))
		}
		if showSavings {
			savingsStr := ""
			if h.Savings > 0 {
				savingsStr = fmt.Sprintf("Save %.0f %s via %s", h.Savings, h.Currency, hotelSourceLabel(h.CheapestSource))
			}
			row = append(row, savingsStr)
		}
		row = append(row, amenStr)
		rows = append(rows, row)
	}

	models.FormatTable(os.Stdout, headers, rows)

	// Per-property links (photos + booking), numbered to the table's "#"
	// column, so every hotel shown is directly viewable and bookable.
	printHotelLinks(os.Stdout, result.Hotels, location)

	// Transparency: surface providers that errored or were disabled so the
	// user knows the listed prices may be incomplete (e.g. Booking.com — the
	// primary discount source — being unavailable). Additive: JSON output is
	// unchanged and already carries provider_statuses.
	if warn := formatProviderWarning(result.ProviderStatuses); warn != "" {
		fmt.Println()
		fmt.Println(warn)
	}

	// Per-night-cap notices: name any hotel whose rooms could not meet, or could
	// not be checked against, the traveller's limit (set by the budget tiering).
	for _, h := range result.Hotels {
		if h.BudgetNotice != "" {
			fmt.Printf("  %s: %s\n", h.Name, h.BudgetNotice)
		}
	}

	// Summary
	if len(result.Hotels) > 0 {
		var cheapest models.HotelResult
		bestRated := result.Hotels[0]
		for _, h := range result.Hotels {
			// A monthly rent is not a night's price (#802).
			if h.Price > 0 && h.PriceBasis != models.PriceBasisMonthly && (cheapest.Price == 0 || h.Price < cheapest.Price) {
				cheapest = h
			}
			if h.Rating > bestRated.Rating {
				bestRated = h
			}
		}
		parts := []string{}
		if cheapest.Price > 0 {
			parts = append(parts, fmt.Sprintf("Cheapest: %.0f %s (%s)", cheapest.Price, cheapest.Currency, cheapest.Name))
		}
		if bestRated.Rating > 0 {
			parts = append(parts, fmt.Sprintf("Top rated: %.1f (%s)", bestRated.Rating, bestRated.Name))
		}
		if len(parts) > 0 {
			models.Summary(os.Stdout, strings.Join(parts, " · "))
		}
	}

	// --explain: per-hotel profile match breakdown.
	if explain {
		fmt.Println()
		prefs, _ := preferences.Load()
		for i, h := range result.Hotels {
			matchScore, breakdown := scoring.ComputeProfileMatch(prefs, scoring.DiscoverInput{
				CityName:    location,
				HotelPrice:  hotelScalePrice(h), // per night, also for a monthly rent
				Total:       hotelScalePrice(h),
				HotelRating: h.Rating,
				HotelName:   h.Name,
			})
			printMatchBreakdown(fmt.Sprintf("#%d %s", i+1, truncateName(h.Name, 30)), matchScore, breakdown)
		}
	}

	return nil
}

// hotelSearchLinks builds per-property links so the user can view photos and
// book. Booking.com is listed first (captures the user's negotiated rate and
// shows full photo galleries); Google Hotels is the cross-check. Both are
// deterministic search-interface URLs keyed on the hotel name (+ location),
// not fabricated per-resource deep links.
func hotelSearchLinks(h models.HotelResult, location string) (booking, google string) {
	q := strings.TrimSpace(h.Name)
	loc := strings.TrimSpace(location)
	if loc != "" && !strings.Contains(strings.ToLower(q), strings.ToLower(loc)) {
		q = q + " " + loc
	}
	enc := url.QueryEscape(q)
	booking = "https://www.booking.com/searchresults.html?ss=" + enc
	google = "https://www.google.com/travel/search?q=" + enc
	return
}

// printHotelLinks lists per-property photo/booking links beneath the hotel
// table, numbered to match the "#" column. Always prints when hotels exist so
// every option is directly viewable; the direct image URL is included when the
// provider supplied one.
func printHotelLinks(w io.Writer, hotels []models.HotelResult, location string) {
	if len(hotels) == 0 {
		return
	}
	_, _ = fmt.Fprintln(w)
	_, _ = fmt.Fprintln(w, "Links (photos & booking):")
	for i, h := range hotels {
		booking, google := hotelSearchLinks(h, location)
		_, _ = fmt.Fprintf(w, "  [%d] %s\n", i+1, h.Name)
		_, _ = fmt.Fprintf(w, "      Booking.com:   %s\n", booking)
		_, _ = fmt.Fprintf(w, "      Google Hotels: %s\n", google)
		if u := strings.TrimSpace(h.ImageURL); u != "" {
			_, _ = fmt.Fprintf(w, "      Photo:         %s\n", u)
		}
	}
}

// formatProviderWarning builds a one-line transparency warning when any
// provider errored or was disabled, so the user knows the listed prices may be
// incomplete. Returns "" when every provider reported "ok" (or there are
// none), in which case the caller prints nothing. Pure function — no I/O — so
// it can be unit-tested with fabricated ProviderStatus structs.
func formatProviderWarning(statuses []models.ProviderStatus) string {
	total := len(statuses)
	if total == 0 {
		return ""
	}

	var down, hints []string
	for _, s := range statuses {
		switch s.Status {
		case models.StatusError, models.StatusDisabled, models.StatusFailed, models.StatusTimeout, models.StatusRateLimited:
		default:
			continue
		}
		label := s.Name
		if label == "" {
			label = s.ID
		}
		detail := truncateErr(s.Error)
		if detail == "" {
			detail = s.Status
		}
		down = append(down, fmt.Sprintf("%s: %s", label, detail))
		if s.FixHint != "" {
			hints = append(hints, fmt.Sprintf("%s — %s", label, s.FixHint))
		}
	}
	if len(down) == 0 {
		return ""
	}

	warn := fmt.Sprintf("%s %d of %d sources unavailable (%s) — listed prices may be incomplete.",
		models.Yellow("⚠"), len(down), total, strings.Join(down, ", "))
	if len(hints) > 0 {
		warn += "\n  Fix: " + strings.Join(hints, "; ")
	}
	return warn
}

// truncateErr trims provider error strings to a single short, single-line
// fragment suitable for inline display in the warning.
func truncateErr(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = strings.TrimSpace(s[:i])
	}
	const max = 60
	if len(s) > max {
		s = strings.TrimSpace(s[:max-1]) + "…"
	}
	return s
}

func hotelSourceLabels(h models.HotelResult) string {
	if len(h.Sources) == 0 {
		return ""
	}
	seen := make(map[string]struct{}, len(h.Sources))
	labels := make([]string, 0, len(h.Sources))
	for _, src := range h.Sources {
		label := hotelSourceLabel(src.Provider)
		if label == "" {
			continue
		}
		if _, ok := seen[label]; ok {
			continue
		}
		seen[label] = struct{}{}
		labels = append(labels, label)
	}
	return strings.Join(labels, ", ")
}

func hotelSourceLabel(provider string) string {
	switch strings.ToLower(strings.TrimSpace(provider)) {
	case "google_hotels":
		return "Google"
	case "trivago":
		return "Trivago"
	case "airbnb":
		return "Airbnb"
	case "booking", "booking.com": // provider runtime id, built-in search tag
		return "Booking"
	default:
		return strings.TrimSpace(provider)
	}
}

// maybeShowAccomHackTip checks whether the stay is >= 4 nights and, if so,
// runs an accommodation split search. When a saving is found it prints a
// one-line tip pointing to `trvl hacks-accom`.
func maybeShowAccomHackTip(ctx context.Context, city, checkIn, checkOut, currency string, guests int) {
	if checkIn == "" || checkOut == "" {
		return
	}

	// Quick night count without importing time directly.
	in, err1 := models.ParseDate(checkIn)
	out, err2 := models.ParseDate(checkOut)
	if err1 != nil || err2 != nil {
		return
	}
	nights := int(out.Sub(in).Hours() / 24)
	if nights < 4 {
		return
	}

	// Run split detection with a short timeout so it doesn't slow down the
	// main hotel search output.
	tipCtx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()

	detected := hacks.DetectAccommodationSplit(tipCtx, hacks.AccommodationSplitInput{
		City:      city,
		CheckIn:   checkIn,
		CheckOut:  checkOut,
		Currency:  currency,
		MaxSplits: 3,
		Guests:    guests,
	})

	if len(detected) > 0 {
		h := detected[0]
		cur := h.Currency
		if cur == "" {
			cur = "EUR"
		}
		fmt.Println()
		fmt.Printf("  %s Tip: split this %d-night stay across hotels — saves %s %.0f\n",
			models.Yellow("!"), nights, cur, h.Savings)
		fmt.Printf("    Run: trvl hacks-accom %q --checkin %s --checkout %s\n",
			city, checkIn, checkOut)
	}
}

// hotelsEmptyMessage says "No hotels found." only when every provider
// answered; otherwise it reports partial coverage and the providers that
// failed, so a blocked provider is not read as an empty city (MIK-8032).
func hotelsEmptyMessage(result *models.HotelSearchResult) string {
	c := models.ComputeCompleteness(result.ProviderStatuses)
	msg := "No hotels returned. " + c.IncompleteNote() + "\n" + models.ProviderFailureLines(result.ProviderStatuses)
	if c.MayClaimExhaustive() {
		msg = "No hotels found."
	}
	msg += models.SwitchedOffNote(result.ProviderStatuses)
	if note := hotelsFartherNote(result); note != "" {
		msg += "\n" + note
	}
	if note := hotelsOmissionNotes(result); note != "" {
		msg += "\n" + note
	}
	return msg
}

// hotelScalePrice is the figure the price colour scale ranks a row by: a
// monthly rental by its per-night key, so its rent does not read as dear.
func hotelScalePrice(h models.HotelResult) float64 {
	if h.PerNightKey > 0 {
		return h.PerNightKey
	}
	return h.Price
}

// firstNightlyHotel is the top row priced per night, skipping monthly rents.
func firstNightlyHotel(result *models.HotelSearchResult) (models.HotelResult, bool) {
	if result == nil {
		return models.HotelResult{}, false
	}
	for _, h := range result.Hotels {
		if h.PriceBasis != models.PriceBasisMonthly {
			return h, true
		}
	}
	return models.HotelResult{}, false
}

// hotelsOmissionNotes says how many monthly rentals and how many data-error
// prices the list left out, and explains the monthly rentals it shows; empty
// when none applies.
func hotelsOmissionNotes(result *models.HotelSearchResult) string {
	var parts []string
	for _, n := range []string{hotels.MonthlyOmittedNote(result.MonthlyOmitted), hotels.ImplausibleOmittedNote(result.ImplausibleOmitted), hotels.MonthlyRowsNote(result.Hotels)} {
		if n != "" {
			parts = append(parts, n)
		}
	}
	return strings.Join(parts, " ")
}

// hotelsFartherNote says how many hotels the distance cap left out and how to
// bring them back; empty when it left none out.
func hotelsFartherNote(result *models.HotelSearchResult) string {
	limited := hotels.GoogleRadiusApplied(result.MaxDistanceKm, result.ProviderStatuses)
	if result.FartherOmitted <= 0 && !limited {
		return ""
	}
	note := fmt.Sprintf("Google limited its results to %g km, so farther hotels may exist", result.MaxDistanceKm)
	if result.FartherOmitted > 0 {
		noun := "hotels"
		if result.FartherOmitted == 1 {
			noun = "hotel"
		}
		note = fmt.Sprintf("Left out %d %s farther than %g km from the centre", result.FartherOmitted, noun, result.MaxDistanceKm)
		if limited {
			note += fmt.Sprintf("; Google limited its results to %g km, so this counts only hotels trvl itself removed", result.MaxDistanceKm)
		}
	}
	return note + "; use --max-distance to include them."
}
