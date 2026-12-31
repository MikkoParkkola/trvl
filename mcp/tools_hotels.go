package mcp

import (
	"context"
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/MikkoParkkola/trvl/internal/hotels"
	"github.com/MikkoParkkola/trvl/internal/models"
	"github.com/MikkoParkkola/trvl/internal/preferences"
	"github.com/MikkoParkkola/trvl/internal/pricefeed"
	"github.com/MikkoParkkola/trvl/internal/pricesignal"
	"github.com/MikkoParkkola/trvl/internal/profile"
)

var searchHotelsFunc = hotels.SearchHotels

// getHotelReviewsFunc is the review fetch seam, stubbed by offline tests.
var getHotelReviewsFunc = hotels.GetHotelReviews

type hotelSearchRequest struct {
	Location string
	CheckIn  string
	CheckOut string
	Options  hotels.HotelSearchOptions
	Prefs    *preferences.Preferences
}

type hotelSearchResponse struct {
	*models.HotelSearchResult
	Suggestions []Suggestion `json:"suggestions,omitempty"`
	// BudgetOmitted counts hotels the 50 KB reply budget left out.
	BudgetOmitted int `json:"budget_omitted,omitempty"`
}

// --- Tool definitions ---

func searchHotelsTool() ToolDef {
	return ToolDef{
		Name:        "search_hotels",
		Title:       "Search Hotels",
		Description: "Discover hotel candidates via Google Hotels, Trivago, Booking.com when available, and user-configured external providers. Prices from this broad search are lead-in search prices, not checkout-final quotes; for traveller-facing accommodation decisions use search_accommodations, which verifies room-level offers against the requested criteria. For final trip-cost ranking, verify shortlisted hotels with search_hotels_with_details or hotel_rooms and rank on room-level total_price or tax-inclusive provider totals when present. IMPORTANT: call get_preferences before your first search in a conversation. If the profile is empty, interview the user first - get_preferences returns instructions. Preferences are applied server-side (star/rating filters, hostel exclusion, neighborhood prioritization) but also check the notes field for soft preferences like 'boutique only' or 'no chains' and apply those yourself.",
		InputSchema: InputSchema{
			Type:       "object",
			Properties: hotelSearchInputProperties(),
			Required:   []string{"location", "check_in", "check_out"},
		},
		OutputSchema: hotelSearchOutputSchema(),
		Annotations: &ToolAnnotations{
			Title:          "Search Hotels",
			ReadOnlyHint:   true,
			IdempotentHint: true,
			OpenWorldHint:  true,
		},
	}
}

func hotelPricesToolBase() ToolDef {
	return ToolDef{
		Name:        "hotel_prices",
		Title:       "Hotel Prices Comparison",
		Description: "Get exposed booking-provider prices for a specific Google Hotels property. Works with Google hotel ids only; for a hotel from another source call hotel_rooms with hotel_name. Use as a provider comparison, not a rate guarantee; for booking decisions prefer room-level totals from hotel_rooms or search_hotels_with_details when available. EXTRA SIGNALS (use them when present): `price_position` shows where this price sits in the property's own history (only trust the verdict when `confident` is true); `booking_readiness` is a composite verdict (ready, caution, unverified) for the selected lowest-price seller — anything below `ready` means verify before booking, and `booking_readiness_reasons` explains why. This endpoint can reach `ready` when that seller supplies cancellation terms; otherwise it reports a conditional caution ceiling. Signals are never borrowed from another seller.",
		InputSchema: InputSchema{
			Type: "object",
			Properties: map[string]Property{
				"hotel_id":  {Type: "string", Description: "Google Hotels property ID (/g/…, ChIJ… or 0x…:0x…) from a search_hotels row; ids from other sources are refused"},
				"check_in":  {Type: "string", Description: "Check-in date in YYYY-MM-DD format"},
				"check_out": {Type: "string", Description: "Check-out date in YYYY-MM-DD format"},
				"currency":  {Type: "string", Description: "Currency code (e.g. USD, EUR). Default: USD"},
				"location":  {Type: "string", Description: "Optional: the hotel's name or its city (for example the name of the search row). Give it so Google's search page can supply the lead-in price when the price call answers without partner prices"},
			},
			Required: []string{"hotel_id", "check_in", "check_out"},
		},
		OutputSchema: hotelPricesOutputSchema(),
		Annotations: &ToolAnnotations{
			Title:          "Hotel Prices Comparison",
			ReadOnlyHint:   true,
			IdempotentHint: true,
			OpenWorldHint:  true,
		},
	}
}

// --- Tool handlers ---

func buildHotelSearchRequest(args map[string]any) (hotelSearchRequest, error) {
	return buildHotelSearchRequestCtx(context.Background(), args)
}

// buildHotelSearchRequestCtx is buildHotelSearchRequest with the dates checked
// on the clock the call was resolved with.
func buildHotelSearchRequestCtx(ctx context.Context, args map[string]any) (hotelSearchRequest, error) {
	location := models.ResolveLocationName(argString(args, "location"))
	checkIn := argString(args, "check_in")
	checkOut := argString(args, "check_out")

	if location == "" || checkIn == "" || checkOut == "" {
		return hotelSearchRequest{}, fmt.Errorf("location, check_in, and check_out are required")
	}

	// Validate dates.
	if err := validateDateRangeCtx(ctx, checkIn, checkOut); err != nil {
		return hotelSearchRequest{}, err
	}

	// Parse amenities filter: comma-separated or JSON array, trimmed, lowercased.
	var amenities []string
	if raw := argStringSlice(args, "amenities"); len(raw) > 0 {
		for _, a := range raw {
			a = strings.ToLower(strings.TrimSpace(a))
			if a != "" {
				amenities = append(amenities, a)
			}
		}
	}

	// Load preferences early — used for guest count default and filter overrides.
	prefs, _ := preferences.Load()

	currency := strings.ToUpper(argString(args, "currency"))
	if currency == "" && prefs != nil {
		currency = strings.ToUpper(prefs.DisplayCurrency)
	}

	guests, childAges, _ := hotelPartyArgs(args, prefs)

	unverified, err := hotels.ParseUnverified(argString(args, "unverified"))
	if err != nil {
		return hotelSearchRequest{}, err
	}
	providerList, err := hotels.ParseHotelProviders(argString(args, "provider"))
	if err != nil {
		return hotelSearchRequest{}, err
	}
	providerTimeout, err := argProviderTimeout(args)
	if err != nil {
		return hotelSearchRequest{}, err
	}

	opts := hotels.HotelSearchOptions{
		Unverified:         unverified,
		Providers:          providerList,
		ProviderTimeout:    providerTimeout,
		CheckIn:            checkIn,
		StayTerm:           hotels.StayAuto, // a month or more also lists monthly rentals (#802)
		CheckOut:           checkOut,
		Guests:             guests,
		ChildrenAges:       childAges,
		Rooms:              argInt(args, "rooms", 0),
		Currency:           currency,
		Stars:              argInt(args, "stars", 0),
		Sort:               argString(args, "sort"),
		MinPrice:           argFloat(args, "min_price", 0),
		MaxPrice:           argFloat(args, "max_price", 0),
		MinRating:          argFloat(args, "min_rating", 0),
		MaxDistanceKm:      argFloat(args, "max_distance", hotels.DefaultMaxDistanceKm),
		Amenities:          amenities,
		EnrichAmenities:    argBool(args, "enrich_amenities", false),
		EnrichRooms:        argBool(args, "enrich_rooms", true),
		FreeCancellation:   argBool(args, "free_cancellation", false),
		RefundableRequired: argBool(args, "refundable_required", false),
		PropertyType:       argString(args, "property_type"),
		PropertyTypeFilter: argString(args, "property_type"),
		Brand:              argString(args, "brand"),
		EcoCertified:       argBool(args, "eco_certified", false),
		MinBedrooms:        argInt(args, "min_bedrooms", 0),
		MinBathrooms:       argInt(args, "min_bathrooms", 0),
		MinBeds:            argInt(args, "min_beds", 0),
		RoomType:           argString(args, "room_type"),
		Superhost:          argBool(args, "superhost", false),
		InstantBook:        argBool(args, "instant_book", false),
		MaxDistanceM:       argInt(args, "max_distance_m", 0),
		Sustainable:        argBool(args, "sustainable", false),
		MealPlan:           argBool(args, "meal_plan", false),
		IncludeSoldOut:     argBool(args, "include_sold_out", false),
		MustHaveKitchen:    argBool(args, "must_have_kitchen", false),
		MustHaveWifi:       argBool(args, "must_have_wifi", false),
		MustHaveWorkspace:  argBool(args, "must_have_workspace", false),
	}

	// Apply user preferences when MCP caller hasn't set these explicitly.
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

	// Apply profile hints as defaults — lower priority than preferences and
	// explicit caller args. Only fill in fields still at their zero values.
	prof, _ := profile.Load()
	hints := profile.HotelHints(prof, location)
	if _, explicit := args["stars"]; !explicit && opts.Stars == 0 && hints.MinStars > 0 {
		opts.Stars = hints.MinStars
	}
	// NOTE: hints.MaxPrice (profile average nightly rate × budget flex) is
	// deliberately NOT applied here. Seeding a hard price ceiling from a derived
	// profile average silently truncates results the caller never asked to
	// exclude — the exact bug fixed for flights in #453 (search_flights was
	// dropping cheap options below a profile-derived cap). A genuine user
	// preference (prefs.BudgetPerNightMax, applied above) still constrains the
	// search; a profile *hint* must not. Do not re-add a hints.MaxPrice seed.
	if _, explicit := args["property_type"]; !explicit && opts.PropertyType == "" && hints.PropertyType != "" {
		opts.PropertyType = hints.PropertyType // steers the sources only; PropertyTypeFilter stays empty
	}
	if _, explicit := args["guests"]; !explicit && opts.Guests == 2+len(opts.ChildrenAges) && hints.Guests > 0 {
		// Only a defaulted count (2 adults plus the children) yields to the
		// profile hint; a number the caller gave never does, and the children
		// are added to the hint only, never to the caller's count.
		if prefs == nil || prefs.DefaultCompanions == 0 {
			opts.Guests = hints.Guests + len(opts.ChildrenAges)
		}
	}

	return hotelSearchRequest{
		Location: location,
		CheckIn:  checkIn,
		CheckOut: checkOut,
		Options:  opts,
		Prefs:    prefs,
	}, nil
}

func runHotelSearch(ctx context.Context, req hotelSearchRequest) (*models.HotelSearchResult, error) {
	result, err := searchHotelsFunc(ctx, req.Location, req.Options)
	if err != nil {
		return nil, err
	}

	// Post-filter with preference-based filters (dormitories, en-suite, districts).
	if req.Prefs != nil {
		result.Hotels = preferences.FilterHotels(result.Hotels, req.Location, req.Prefs)
		result.Count = len(result.Hotels)
	}

	// Shared CLI+MCP post-search policy: when the party includes children, never
	// surface adults-only properties. Same applicator the CLI uses, so the two
	// surfaces cannot drift. hidden count is ignored here — the structured Count
	// already reflects the exclusion.
	hotels.ApplySharedHotelPolicy(result, len(req.Options.ChildrenAges) > 0)

	return result, nil
}

func handleSearchHotels(ctx context.Context, args map[string]any, elicit ElicitFunc, sampling SamplingFunc, progress ProgressFunc) ([]ContentBlock, interface{}, error) {
	req, err := buildHotelSearchRequestCtx(ctx, args)
	if err != nil {
		return nil, nil, err
	}

	note := hotelOfferNote(ctx, offerRegistry.Load(), elicit) // #912: ask before searching
	result, err := runHotelSearch(ctx, req)
	if err != nil {
		return nil, nil, err
	}

	// Build suggestions for progressive disclosure.
	suggestions := hotelSuggestions(result, req.Options)

	// The orchestrating LLM receives the hotel list in structuredContent JSON
	// and can select and rank picks without any server-side sampling round-trip.
	// (curateHotelsViaSampling was removed: sampling is not wired in production.)
	// The summary describes every hotel found; when the 50 KB reply budget cuts
	// the list, the lowest-ranked rows go first and the hotels the summary
	// names stay.
	summary := hotelSummary(result, req.Location)
	total := len(result.Hotels)
	pinned := hotelSummaryPins(result.Hotels)
	content, structured, err := fitReply(result.Hotels, hotelRowsDrop(func(h models.HotelResult) bool { return pinned[hotelPinKey(h)] }, req.Options.Currency, stayNights(req.CheckIn, req.CheckOut)),
		func(shown []models.HotelResult, trimmed bool) (string, any) {
			view := *result
			view.Hotels, view.Count = shown, len(shown)
			resp := hotelSearchResponse{HotelSearchResult: &view, Suggestions: suggestions}
			if !trimmed {
				return summary, resp
			}
			resp.BudgetOmitted = total - len(shown)
			if resp.BudgetOmitted == 0 { // only room lists were shortened
				return summary + roomsShortenedNote, resp
			}
			return summary + budgetNote(len(shown), total, "hotels", "stars, min_rating, max_price or property_type, or change sort"), resp
		})
	return withOfferNote(note, content), structured, err
}

// hotelSummaryPins marks the hotels hotelSummaryText names (the lead-in and
// the highest rated) so a budget cut never drops a row the text points at.
func hotelSummaryPins(list []models.HotelResult) map[string]bool {
	pins := map[string]bool{}
	if cheapest := pricefeed.CheapestHotel(list); cheapest.Price > 0 {
		pins[hotelPinKey(cheapest)] = true
	}
	if best := highestRatedHotel(list); best != nil {
		pins[hotelPinKey(*best)] = true
	}
	return pins
}

func hotelPinKey(h models.HotelResult) string { return h.HotelID + "|" + h.Name }

// highestRatedHotel returns the first hotel with the top rating, or nil when
// none is rated.
func highestRatedHotel(list []models.HotelResult) *models.HotelResult {
	var best *models.HotelResult
	for i := range list {
		if list[i].Rating > 0 && (best == nil || list[i].Rating > best.Rating) {
			best = &list[i]
		}
	}
	return best
}

// getHotelPricesWithOptsFunc is the price lookup; tests replace it.
var getHotelPricesWithOptsFunc = hotels.GetHotelPricesWithOpts

func handleHotelPrices(ctx context.Context, args map[string]any, elicit ElicitFunc, sampling SamplingFunc, progress ProgressFunc) ([]ContentBlock, interface{}, error) {
	hotelID := argString(args, "hotel_id")
	checkIn := argString(args, "check_in")
	checkOut := argString(args, "check_out")
	currency := argString(args, "currency")
	if currency == "" {
		currency = "USD"
	}

	if hotelID == "" || checkIn == "" || checkOut == "" {
		return nil, nil, fmt.Errorf("hotel_id, check_in, and check_out are required")
	}

	// Validate dates.
	if err := validateDateRangeCtx(ctx, checkIn, checkOut); err != nil {
		return nil, nil, err
	}

	if !models.IsGoogleHotelID(hotelID) {
		return nil, nil, fmt.Errorf("hotel_id %q is not a Google hotel ID, so hotel_prices cannot price it. Use hotel_rooms with hotel_name for this hotel, or run search_hotels again and take a row whose id starts with /g/, ChIJ or 0x", hotelID)
	}
	guests, childAges, rooms, err := givenHotelParty(args)
	if err != nil {
		return nil, nil, err
	}
	result, err := getHotelPricesWithOptsFunc(ctx, hotels.HotelPriceOpts{
		HotelID: hotelID, CheckIn: checkIn, CheckOut: checkOut, Currency: currency,
		Location: argString(args, "location"),
		Guests:   guests, ChildrenAges: childAges, Rooms: rooms,
	})
	if err != nil {
		return nil, nil, err
	}

	// MIK-6229/6232: log price history + compute price-position signal and
	// booking-readiness verdict. Best-effort: errors are silently discarded so
	// a store failure never breaks the tool response.
	pricePos, readiness := hotelPriceSignals(hotelID, checkIn, result)

	// Build enriched response with price_position and booking_readiness.
	type enrichedHotelPriceResult struct {
		*models.HotelPriceResult
		PricePosition           *pricesignal.Position `json:"price_position,omitempty"`
		BookingReadiness        string                `json:"booking_readiness,omitempty"`
		BookingReadinessReasons []string              `json:"booking_readiness_reasons,omitempty"`
		// The ceiling stops an agent reading missing seller evidence as a finding
		// about the hotel. It is conditional: providers can carry cancellation
		// terms, but the selected seller may omit them.
		BookingReadinessCeiling        string   `json:"booking_readiness_ceiling,omitempty"`
		BookingReadinessCeilingReasons []string `json:"booking_readiness_ceiling_reasons,omitempty"`
	}
	enriched := enrichedHotelPriceResult{HotelPriceResult: result, PricePosition: pricePos}
	if readiness != nil {
		enriched.BookingReadiness = string(readiness.Readiness)
		enriched.BookingReadinessReasons = readiness.Reasons
		if readiness.Capped() {
			enriched.BookingReadinessCeiling = string(readiness.Ceiling)
			enriched.BookingReadinessCeilingReasons = readiness.CeilingReasons
		}
	}

	summary := fmt.Sprintf("Found %d booking providers for hotel %s (%s to %s).",
		len(result.Providers), hotelID, checkIn, checkOut)
	if cheapest := pricefeed.CheapestProvider(result.Providers); cheapest.Price > 0 {
		summary += fmt.Sprintf(" Cheapest: %s %.0f via %s.", cheapest.Currency, cheapest.Price, cheapest.Provider)
	}

	content, err := buildAnnotatedContentBlocks(summary, enriched)
	if err != nil {
		return nil, nil, err
	}

	return content, enriched, nil
}

// --- Summary builders ---

// hotelFartherNote says how many hotels the distance cap left out and how to
// bring them back; empty when it left none out.
func hotelFartherNote(omitted int, capKm float64, statuses []models.ProviderStatus) string {
	limited := hotels.GoogleRadiusApplied(capKm, statuses)
	if omitted <= 0 && !limited {
		return ""
	}
	note := fmt.Sprintf(" Google limited its results to %g km, so farther hotels may exist", capKm)
	if omitted > 0 {
		noun := "hotels"
		if omitted == 1 {
			noun = "hotel"
		}
		note = fmt.Sprintf(" Left out %d %s farther than %g km from the centre", omitted, noun, capKm)
		if limited {
			note += fmt.Sprintf("; Google limited its results to %g km, so this counts only hotels trvl itself removed", capKm)
		}
	}
	return note + "; set max_distance to include them."
}

func hotelSummary(result *models.HotelSearchResult, location string) string {
	return hotelSummaryText(result, location) + hotelMonthlyNote(result.MonthlyOmitted, result.Hotels) + hotelImplausibleNote(result.ImplausibleOmitted)
}

// hotelImplausibleNote says how many hotels a data-error price left out.
func hotelImplausibleNote(n int) string {
	if note := hotels.ImplausibleOmittedNote(n); note != "" {
		return " " + note
	}
	return ""
}

// hotelMonthlyNote says how many monthly rentals the list left out, or
// explains the ones it shows; empty when neither applies.
func hotelMonthlyNote(omitted int, rows []models.HotelResult) string {
	note := strings.TrimSpace(hotels.MonthlyOmittedNote(omitted) + " " + hotels.MonthlyRowsNote(rows))
	if note == "" {
		return ""
	}
	return " " + note
}

func hotelSummaryText(result *models.HotelSearchResult, location string) string {
	if !result.Success || result.Count == 0 {
		if result.Error != "" {
			return fmt.Sprintf("Hotel search in %s failed: %s", location, result.Error)
		}
		if msg, ok := incompleteAbsence("hotels in "+location, result.ProviderStatuses); ok {
			return msg + hotelFartherNote(result.FartherOmitted, result.MaxDistanceKm, result.ProviderStatuses)
		}
		if result.FartherOmitted > 0 {
			return fmt.Sprintf("No hotels found within %g km of the centre of %s.%s", result.MaxDistanceKm, location, hotelFartherNote(result.FartherOmitted, result.MaxDistanceKm, result.ProviderStatuses))
		}
		return fmt.Sprintf("No hotels found in %s.", location) + models.SwitchedOffNote(result.ProviderStatuses) + hotelFartherNote(result.FartherOmitted, result.MaxDistanceKm, result.ProviderStatuses)
	}

	summary := fmt.Sprintf("Found %d hotels in %s.", result.Count, location) + hotelFartherNote(result.FartherOmitted, result.MaxDistanceKm, result.ProviderStatuses)

	// Cheapest headline goes through the currency-cohort guard: a nominally-small
	// unconverted foreign price must not crown the "Lowest lead-in" line ahead of
	// the true comparable minimum.
	cheapest := pricefeed.CheapestHotel(result.Hotels)
	hasCheapest := cheapest.Price > 0

	if note := result.Completeness.IncompleteNote(); note != "" {
		summary = note + " " + summary
	}

	if hasCheapest {
		summary += fmt.Sprintf(" Lowest lead-in: %s%.0f/night (%s).",
			cheapest.Currency, cheapest.Price, cheapest.Name)
	}

	// Find highest rated (the same pick hotelSummaryPins keeps in a cut reply).
	bestRated := highestRatedHotel(result.Hotels)
	if bestRated != nil && (!hasCheapest || bestRated.Name != cheapest.Name) {
		summary += fmt.Sprintf(" Highest rated: %s (%.1f/10).", bestRated.Name, bestRated.Rating)
	}
	if bookingCount := countHotelsWithProvider(result.Hotels, "booking", "booking.com"); bookingCount > 0 {
		noun := "matches"
		if bookingCount == 1 {
			noun = "match"
		}
		summary += fmt.Sprintf(" Includes %d Booking.com %s.", bookingCount, noun)
	}
	summary += " Treat search prices as lead-in until verified with room/detail totals."

	return summary
}

// countHotelsWithProvider counts hotels with a source from any of the given
// provider tags (Booking is "booking.com" from the built-in search and
// "booking" from the provider runtime).
func countHotelsWithProvider(hotels []models.HotelResult, providers ...string) int {
	count := 0
	for _, hotel := range hotels {
		for _, source := range hotel.Sources {
			if slices.Contains(providers, source.Provider) {
				count++
				break
			}
		}
	}
	return count
}

// --- Hotel reviews ---

func hotelReviewsTool() ToolDef {
	return ToolDef{
		Name:        "hotel_reviews",
		Title:       "Hotel Reviews",
		Description: "Get guest reviews for a specific hotel from Google Hotels. Returns review text, ratings, authors, and dates, plus aggregate statistics.",
		InputSchema: InputSchema{
			Type: "object",
			Properties: map[string]Property{
				"hotel_id": {Type: "string", Description: "Google Hotels property ID (from search_hotels results)"},
				"limit":    {Type: "integer", Description: "Maximum number of reviews to return (default: 10)"},
				"sort":     {Type: "string", Description: "Sort order: newest, highest, lowest (default: newest)"},
			},
			Required: []string{"hotel_id"},
		},
		OutputSchema: hotelReviewsOutputSchema(),
		Annotations: &ToolAnnotations{
			Title:          "Hotel Reviews",
			ReadOnlyHint:   true,
			IdempotentHint: true,
			OpenWorldHint:  true,
		},
	}
}

func handleHotelReviews(ctx context.Context, args map[string]any, elicit ElicitFunc, sampling SamplingFunc, progress ProgressFunc) ([]ContentBlock, interface{}, error) {
	hotelID := argString(args, "hotel_id")
	if hotelID == "" {
		return nil, nil, fmt.Errorf("hotel_id is required")
	}

	opts := hotels.ReviewOptions{
		Limit: argInt(args, "limit", 10),
		Sort:  argString(args, "sort"),
	}
	if opts.Sort == "" {
		opts.Sort = "newest"
	}

	result, err := getHotelReviewsFunc(ctx, hotelID, opts)
	if err != nil {
		return nil, nil, err
	}

	summary := fmt.Sprintf("Found %d reviews for hotel %s.", result.Count, hotelID)
	if result.Name != "" {
		summary = fmt.Sprintf("Found %d reviews for %s.", result.Count, result.Name)
	}
	if result.Summary.AverageRating > 0 {
		summary += fmt.Sprintf(" Average rating: %.1f/5 (%d total).",
			result.Summary.AverageRating, result.Summary.TotalReviews)
	}

	total := len(result.Reviews)
	return fitReply(result.Reviews, dropTail[models.HotelReview](nil), func(shown []models.HotelReview, trimmed bool) (string, any) {
		view := *result
		view.Reviews, view.Count = shown, len(shown)
		resp := hotelReviewsResponse{HotelReviewResult: &view}
		if !trimmed {
			return summary, resp
		}
		resp.BudgetOmitted = total - len(shown)
		return summary + budgetNote(len(shown), total, "reviews", ""), resp
	})
}

// hotelReviewsResponse is the hotel_reviews reply: the review result plus how
// many reviews the 50 KB reply budget left out.
type hotelReviewsResponse struct {
	*models.HotelReviewResult
	BudgetOmitted int `json:"budget_omitted,omitempty"`
}

// --- Hotel rooms ---

func hotelRoomsToolBase() ToolDef {
	return ToolDef{
		Name:  "hotel_rooms",
		Title: "Hotel Room Availability",
		Description: "Search room types and per-night pricing for a specific hotel by name. " +
			"Resolves the hotel via Google Hotels entity search, then fetches room-level availability. " +
			"Use this to verify shortlisted hotels before making a final price recommendation. " +
			"When booking_url is provided (from search_hotels results), also fetches rich room data " +
			"from the Booking.com detail page: room descriptions, bed types, sizes, amenities, " +
			"cancellation/refundability, board, and nightly-vs-total price metadata.",
		InputSchema: InputSchema{
			Type: "object",
			Properties: map[string]Property{
				"hotel_id":    {Type: "string", Description: "Google Hotels property ID from search_hotels results. When provided, used directly — skips the hotel-name lookup and avoids resolving to the wrong property."},
				"hotel_name":  {Type: "string", Description: "Hotel name and optional city, e.g. 'Beverly Hills Heights, Tenerife'. Required only when hotel_id is absent; also used as a location hint."},
				"check_in":    {Type: "string", Description: "Check-in date in YYYY-MM-DD format"},
				"check_out":   {Type: "string", Description: "Check-out date in YYYY-MM-DD format"},
				"currency":    {Type: "string", Description: "Currency code (e.g. USD, EUR). Default: USD"},
				"booking_url": {Type: "string", Description: "Booking.com hotel URL from search_hotels results (enables rich room data: descriptions, bed types, sizes, amenities, cancellation, board, and price metadata)"},
			},
			Required: []string{"check_in", "check_out"},
		},
		OutputSchema: hotelRoomsOutputSchema(),
		Annotations: &ToolAnnotations{
			Title:          "Hotel Room Availability",
			ReadOnlyHint:   true,
			IdempotentHint: true,
			OpenWorldHint:  true,
		},
	}
}

func handleHotelRooms(ctx context.Context, args map[string]any, elicit ElicitFunc, sampling SamplingFunc, progress ProgressFunc) ([]ContentBlock, interface{}, error) {
	hotelID := argString(args, "hotel_id")
	hotelName := argString(args, "hotel_name")
	checkIn := argString(args, "check_in")
	checkOut := argString(args, "check_out")
	currency := argString(args, "currency")
	bookingURL := argString(args, "booking_url")
	// A booking_url outside https booking.com would make the room fetch
	// refuse the whole lookup; drop it and let the Google fetch run alone.
	if bookingURL != "" && !hotels.IsBookingRoomsURL(bookingURL) {
		bookingURL = ""
	}
	if currency == "" {
		currency = "USD"
	}

	if (hotelID == "" && hotelName == "") || checkIn == "" || checkOut == "" {
		return nil, nil, fmt.Errorf("hotel_id or hotel_name, plus check_in and check_out, are required")
	}

	if err := validateDateRangeCtx(ctx, checkIn, checkOut); err != nil {
		return nil, nil, err
	}
	// Only a Google hotel ID resolves rooms; another provider's id would
	// fetch nothing, or the wrong property.
	if hotelID != "" && !models.IsGoogleHotelID(hotelID) {
		return nil, nil, fmt.Errorf("hotel_id %q is not a Google hotel ID (/g/…, ChIJ… or 0x…:0x…); pass hotel_name to look the hotel up", hotelID)
	}

	// Resolved property identity. When the caller supplies a hotel_id (from
	// search_hotels), use it directly — re-running the fuzzy name search can
	// resolve to a different property and fetch room data for the wrong hotel.
	resolvedID := hotelID
	resolvedName := hotelName
	if resolvedID == "" {
		hotel, err := searchHotelByNameFunc(ctx, hotelName, checkIn, checkOut, currency)
		if err != nil {
			return nil, nil, fmt.Errorf("hotel lookup for %q: %w", hotelName, err)
		}
		// Only a Google place ID resolves rooms; another provider's id
		// (Booking's, say) must not be sent as one.
		if !models.IsGoogleHotelID(hotel.HotelID) {
			return nil, nil, fmt.Errorf("hotel %q found (%s) but has no Google ID", hotelName, hotel.Name)
		}
		resolvedID = hotel.HotelID
		resolvedName = hotel.Name
		// Use the booking source's page if the caller didn't provide one.
		if bookingURL == "" {
			bookingURL = hotels.BookingSourceURL(*hotel)
		}
	}

	// Fetch room availability with optional Booking.com enrichment.
	// Pass the hotel name as a location hint for the search-page fallback
	// (entity pages now use deferred data loading). It is a hotel query, not
	// a city; with no hotel_name the hint stays empty and the entity page's
	// city is used as a place.
	locationKind := hotels.LocationArea
	if hotelName != "" {
		locationKind = hotels.LocationHotelQuery
	}
	guests, childAges, rooms, err := givenHotelParty(args)
	if err != nil {
		return nil, nil, err
	}
	availability, err := getRoomAvailabilityWithOptsFunc(ctx, hotels.RoomSearchOptions{
		HotelID:      resolvedID,
		CheckIn:      checkIn,
		CheckOut:     checkOut,
		Currency:     currency,
		BookingURL:   bookingURL,
		Location:     hotelName,
		LocationKind: locationKind,
		Guests:       guests,
		ChildrenAges: childAges,
		Rooms:        rooms,
	})
	if err != nil {
		return nil, nil, fmt.Errorf("room availability for %s: %w", resolvedName, err)
	}

	if availability.Name == "" {
		availability.Name = resolvedName
	}

	var cheapestLine string
	summary := fmt.Sprintf("Found %d room types at %s (%s to %s).",
		len(availability.Rooms), availability.Name, checkIn, checkOut)
	if len(availability.Rooms) == 0 {
		summary = fmt.Sprintf("No individual room types found for %s. Google Hotels may not expose room-level data for this property.", availability.Name)
		if availability.Notice != "" {
			// A withheld price is the reason; don't also blame Google's data.
			// The notice travels in the reply, so the summary points to it.
			summary = fmt.Sprintf("No individual room types found for %s: a room-price source was rate-limited (see the notice).", availability.Name)
		}
	} else {
		// Count rooms with rich Booking.com data.
		bookingRooms := 0
		for _, r := range availability.Rooms {
			if r.Provider == "Booking.com" || r.Description != "" {
				bookingRooms++
			}
		}

		// Find cheapest room.
		cheapest := summaryCheapestRoom(availability.Rooms)
		if cheapest.Price > 0 {
			cheapestLine = fmt.Sprintf(" Cheapest: %s %.0f/night (%s).", cheapest.Currency, cheapest.Price, cheapest.Name)
			summary += cheapestLine
		}
		if bookingRooms > 0 {
			summary += fmt.Sprintf(" %d rooms include rich Booking.com data (descriptions, amenities, bed types).", bookingRooms)
		}
	}

	// The summary describes every room found. When the 50 KB budget cuts the
	// list, rooms go priciest per night first (prices compared on one basis
	// and in one currency), the cheapest per night stays, and the trimmed
	// summary names that room instead of the raw-price pick.
	total, nights := len(availability.Rooms), stayNights(checkIn, checkOut)
	// Rows are indices into availability.Rooms, so exactly one room is
	// pinned even when identical rates share every field.
	pinAt, keptLine := -1, ""
	idx := make([]int, total)
	for i := range idx {
		idx[i] = i
	}
	if total > 0 {
		pinAt = cheapestRoomAt(availability.Rooms, currency, nights)
		kept := availability.Rooms[pinAt]
		if p := roomNightlyIn(kept, currency, nights); !math.IsInf(p, 1) {
			cur := strings.ToUpper(currency)
			if cur == "" {
				cur = kept.Currency
			}
			keptLine = fmt.Sprintf(" Cheapest: %s %.0f/night (%s).", cur, p, kept.Name)
		}
	}
	roomsAt := func(rows []int) []hotels.RoomType {
		out := make([]hotels.RoomType, len(rows))
		for j, i := range rows {
			out[j] = availability.Rooms[i]
		}
		return out
	}
	cut := func(rows []int) ([]int, bool) {
		if len(rows) <= 1 {
			return rows, false
		}
		j := priciestRoomAt(roomsAt(rows), currency, nights, func(pos int) bool { return rows[pos] == pinAt })
		if j < 0 {
			return rows, false
		}
		return slices.Delete(rows, j, j+1), true
	}
	return fitReply(idx, cut, func(rows []int, trimmed bool) (string, any) {
		shown := roomsAt(rows)
		view := *availability
		view.Rooms = shown
		// MIK-6232: attach a booking-readiness verdict. Rooms carry
		// refundability + a classifiable link, so "ready" is reachable here
		// (unlike hotel_prices). It is judged on the rooms in this reply only,
		// so it never rests on a room the budget cut.
		readiness := roomsBookingReadiness(&view)
		enriched := hotelRoomsResponse{
			RoomAvailability:        &view,
			BookingReadiness:        string(readiness.Readiness),
			BookingReadinessReasons: readiness.Reasons,
		}
		if !trimmed {
			return summary, enriched
		}
		enriched.BudgetOmitted = total - len(shown)
		trimmedSummary := summary
		if cheapestLine != "" {
			trimmedSummary = strings.Replace(summary, cheapestLine, keptLine, 1)
		}
		return trimmedSummary + budgetNote(len(shown), total, "rooms", ""), enriched
	})
}
