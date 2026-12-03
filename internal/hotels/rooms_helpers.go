package hotels

import (
	"cmp"
	"context"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/MikkoParkkola/trvl/internal/batchexec"
	"github.com/MikkoParkkola/trvl/internal/models"
)

// providerRateLimitNotice returns a user-facing caution when a provider room
// fetch failed with a retryable condition (bot-wall, 429, transient 5xx) — a
// retry may surface room-level pricing. It returns "" for a genuine hard
// failure or no error, where nothing actionable should be surfaced.
func providerRateLimitNotice(provider string, err error) string {
	if err != nil && models.ClassifyProviderError(err) == models.StatusRateLimited {
		return provider + " room pricing was temporarily unavailable (rate-limited); a retry may surface more room-level offers."
	}
	return ""
}

// bookingRateLimitNotice is the Booking.com-specific caution; see
// providerRateLimitNotice for the rate-limited-vs-failed contract.
func bookingRateLimitNotice(brErr error) string {
	return providerRateLimitNotice("Booking.com", brErr)
}

// appendNotice joins a new notice clause onto an existing notice string,
// space-separated, so multiple degradation cautions (e.g. SerpAPI plus a
// rate-limited Booking fetch) can coexist without one clobbering the other.
// A clause already present is not repeated: SerpAPI, the detail relay and the
// default Google calls all word a Google refusal the same way.
func appendNotice(existing, add string) string {
	if existing == "" {
		return add
	}
	if add == "" || strings.Contains(existing, add) {
		return existing
	}
	return existing + " " + add
}

// sortRoomsByBookability orders rooms so the most actionable, real prices lead.
// Primary key: bookability rank (exact room-level price first, then a real
// "similar" bookable rate, then property-level-only lead-ins). Secondary key:
// effective price ascending so the cheapest real offer in each tier surfaces
// first; rooms with no usable price sink to the bottom of their tier. The sort
// is stable, preserving provider fetch order among otherwise-equal rooms.
func sortRoomsByBookability(rooms []RoomType) {
	sort.SliceStable(rooms, func(i, j int) bool {
		ri, rj := roomBookabilityRank(rooms[i]), roomBookabilityRank(rooms[j])
		if ri != rj {
			return ri < rj
		}
		pi, pj := roomEffectivePrice(rooms[i]), roomEffectivePrice(rooms[j])
		// A usable price (>0) always leads a missing one within the same tier.
		if (pi > 0) != (pj > 0) {
			return pi > 0
		}
		return pi < pj
	})
}

// roomBookabilityRank maps a room's match confidence to a sort rank where a
// lower value leads. An explicit room-level match is the most bookable; a
// "similar" rate is a real bookable price without a nameable room identity;
// everything else (property-level lead-ins, unset) trails.
func roomBookabilityRank(r RoomType) int {
	switch strings.TrimSpace(r.MatchConfidence) {
	case models.RoomInventoryMatchExact:
		return 0
	case models.RoomInventoryMatchSimilar:
		return 1
	default:
		return 2
	}
}

// roomEffectivePrice returns the room's most representative bookable price,
// preferring the headline Price, then nightly, then total. Returns 0 when the
// room carries no usable price.
func roomEffectivePrice(r RoomType) float64 {
	if r.Price > 0 {
		return r.Price
	}
	if r.NightlyPrice > 0 {
		return r.NightlyPrice
	}
	return r.TotalPrice
}

// agodaRoomLevelFn is the room lookup's Agoda fallback. A variable so tests can
// count it apart from the Agoda leg of the search-page fallback's hotel search.
var agodaRoomLevelFn = tryAgodaRoomLevel

// tryAgodaRoomLevel consults Agoda for the hotel's room-level rate so the
// drill-into-one-hotel path includes Agoda alongside Google, SerpAPI, and
// Booking. Agoda's search response already carries per-room-per-night inventory
// (parseAgodaSearch populates HotelResult.RoomTypes), so we run a location
// search, match the target property by ID then name, and convert its rooms.
// Gated on a location hint (same contract as the Google search-page fallback);
// the caller invokes it only when the free Google paths produced no verified
// room price, keeping the live Agoda request off the hot path. Agoda is
// key-free, so this adds a real second priced provider with no credentials.
func tryAgodaRoomLevel(ctx context.Context, opts RoomSearchOptions) ([]RoomType, string) {
	if strings.TrimSpace(opts.Location) == "" {
		return nil, ""
	}
	searchOpts := roomFallbackSearchOptions(opts)
	var results []models.HotelResult
	var lastErr error
	for _, cand := range locationCandidates(opts.Location, opts.LocationKind) {
		// Agoda searches a city: a candidate carrying the hotel name would be
		// resolved to some city ID by its suggest endpoint (#812).
		if cand.scope != SearchScopeArea {
			continue
		}
		r, err := SearchAgoda(ctx, cand.query, searchOpts)
		if err != nil {
			lastErr = err
			continue
		}
		if len(r) > 0 {
			results = r
			break
		}
	}
	if len(results) == 0 {
		// No candidate returned rooms. If the last attempt was a retryable
		// bot-wall rather than a genuine miss, surface it so a withheld Agoda
		// price is not mistaken for absent inventory.
		return nil, providerRateLimitNotice("Agoda", lastErr)
	}
	var hotel *models.HotelResult
	for i := range results {
		if opts.HotelID != "" && results[i].HotelID == opts.HotelID {
			hotel = &results[i]
			break
		}
	}
	if hotel == nil {
		hotel = findBestNameMatch(results, opts.Location)
	}
	if hotel == nil || len(hotel.RoomTypes) == 0 {
		return nil, ""
	}
	return hotelRoomsToRoomTypes(hotel.RoomTypes, opts.Currency), ""
}

// hotelRoomsToRoomTypes converts provider-search model rooms into
// room-availability RoomType entries, defaulting the currency when a room omits
// it. The bool to *bool widening preserves the not-yet-known state for the
// cancellation and breakfast flags a search response did not populate (a bare
// false would wrongly claim "no free cancellation" when the rate simply did not
// say either way).
func hotelRoomsToRoomTypes(rooms []models.Room, defaultCurrency string) []RoomType {
	out := make([]RoomType, 0, len(rooms))
	for _, r := range rooms {
		currency := r.Currency
		if currency == "" {
			currency = defaultCurrency
		}
		rt := RoomType{
			Name:               r.Name,
			Price:              r.Price,
			NightlyPrice:       r.NightlyPrice,
			TotalPrice:         r.TotalPrice,
			TaxesAndFees:       r.TaxesAndFees,
			TaxesFeesIncluded:  r.TaxesFeesIncluded,
			Currency:           currency,
			Provider:           r.Provider,
			ProviderURL:        r.ProviderURL,
			Source:             r.Source,
			RateID:             r.RateID,
			RatePlanName:       r.RatePlanName,
			MatchConfidence:    r.MatchConfidence,
			MaxGuests:          r.MaxGuests,
			BedType:            r.BedType,
			SizeM2:             r.SizeM2,
			Description:        r.Description,
			Amenities:          r.Amenities,
			CancellationPolicy: r.CancellationPolicy,
			Refundable:         r.Refundable,
			Board:              r.Board,
		}
		if r.FreeCancellation {
			v := true
			rt.FreeCancellation = &v
		}
		if r.BreakfastIncluded {
			v := true
			rt.BreakfastIncluded = &v
		}
		out = append(out, rt)
	}
	return out
}

// tryEntityPage attempts to extract room data from the Google Hotels entity
// page. Returns nil rooms if the page uses deferred loading (common since
// mid-2026). The third return value is a location hint extracted from the page
// (e.g. "Paris") which callers can use as a fallback when no Location was
// provided in opts. The error reports a failed or refused fetch; a short or
// deferred page is no error.
func tryEntityPage(ctx context.Context, opts RoomSearchOptions) ([]RoomType, string, string, error) {
	client := DefaultClient()
	entityURL := fmt.Sprintf(
		"https://www.google.com/travel/hotels/entity/%s?q=&dates=%s,%s&hl=en&currency=%s",
		opts.HotelID, opts.CheckIn, opts.CheckOut, opts.Currency,
	)

	status, body, err := client.Get(ctx, entityURL)
	if err != nil {
		return nil, "", "", googleCallErr("hotel entity page request", err)
	}
	// The client answers a Google refusal with its status and a nil error.
	if batchexec.QuotaRefusal(status, body) {
		return nil, "", "", googleCooldownErr(ctx, client, "google hotel entity page", status)
	}
	if status != 200 {
		return nil, "", "", fmt.Errorf("hotel entity page returned status %d", status)
	}
	if len(body) < 500 {
		return nil, "", "", nil
	}

	page := string(body)
	rooms, hotelName := parseRoomsFromPage(page, opts.Currency)

	// Extract location from the entity page so the caller can pass it to the
	// search-page fallback when opts.Location is empty.
	location := extractLocationFromPage(page)

	return rooms, hotelName, location, nil
}

// tryBatchExecutePrices fetches Google's live booking-partner price matrix via
// the yY52ce batchexecute RPC (the entity page's inline data is dead since
// mid-2026) and converts each partner price into a room entry. The matrix is a
// dated, occupancy-specific quote, so the cheapest partner price is promoted to
// room-level "similar" (a real bookable rate without a nameable room identity);
// the remaining prices keep their basis-derived confidence and expose the
// partner URLs (notably Booking.com) so the downstream exact-room fetch can run.
func tryBatchExecutePrices(ctx context.Context, opts RoomSearchOptions) ([]RoomType, string, error) {
	// The RPC alone: trySearchPageFallback runs the search fallback for rooms.
	res, err := hotelPricesRPC(ctx, HotelPriceOpts{
		HotelID:      opts.HotelID,
		CheckIn:      opts.CheckIn,
		CheckOut:     opts.CheckOut,
		Currency:     opts.Currency,
		Guests:       opts.Guests,
		ChildrenAges: opts.ChildrenAges,
		Location:     opts.Location,
	})
	if isNoProviderPricesError(err) {
		return nil, "", nil
	}
	if err != nil {
		return nil, "", err
	}
	if res == nil || len(res.Providers) == 0 {
		return nil, "", nil
	}
	return partnersToRoomTypes(res.Providers, opts.Currency), res.Name, nil
}

// partnersToRoomTypes expands Google's yY52ce partner-price matrix into room
// entries. The matrix is a dated, occupancy-specific quote, so the cheapest
// partner price is a real bookable rate for the stay, not a property lead-in:
// it is promoted to room-level "similar" (no nameable room identity) so it
// reaches the booking-ready gate — mirroring the Agoda and search-page
// fallbacks. Only the cheapest is promoted; the rest keep their basis-derived
// confidence (an explicit room basis still earns "exact"; everything else stays
// property-level), because promoting the whole identity-less ladder trips the
// multi-provider-mixed completeness flag and re-blocks the offer. Partners with
// no usable price are dropped, never emitted as a fabricated room match.
func partnersToRoomTypes(providers []models.ProviderPrice, defaultCurrency string) []RoomType {
	rooms := make([]RoomType, 0, len(providers))
	cheapestIdx, cheapestPrice := -1, 0.0
	for i, p := range providers {
		price := p.Price
		if price <= 0 {
			price = p.NightlyPrice
		}
		if price <= 0 {
			continue
		}
		if cheapestIdx == -1 || price < cheapestPrice {
			cheapestIdx, cheapestPrice = i, price
		}
	}
	for i, p := range providers {
		price := p.Price
		if price <= 0 {
			price = p.NightlyPrice
		}
		if price <= 0 {
			continue
		}
		currency := p.Currency
		if currency == "" {
			currency = defaultCurrency
		}
		match := roomMatchFromPriceBasis(p.PriceBasis)
		nightly := p.NightlyPrice
		if i == cheapestIdx && match == models.RoomInventoryMatchPropertyLevelOnly {
			match = models.RoomInventoryMatchSimilar
			if nightly == 0 && p.TotalPrice == 0 {
				nightly = price
			}
		}
		rooms = append(rooms, RoomType{
			Name:            "Standard Room",
			Price:           price,
			NightlyPrice:    nightly,
			TotalPrice:      p.TotalPrice,
			Currency:        currency,
			Provider:        p.Provider,
			ProviderURL:     p.ProviderURL,
			Source:          "google_hotels", // Google fetched it; p.Provider is the seller
			MatchConfidence: match,
		})
	}
	return rooms
}

// roomMatchFromPriceBasis maps a provider PriceBasis to a room match
// confidence. Only an explicit room-total / tax-inclusive / room-nightly basis
// earns an exact match; every other basis is treated as property_level_only so
// the honesty model never promotes a property lead-in to booking-ready.
func roomMatchFromPriceBasis(basis string) string {
	switch basis {
	case models.PriceBasisRoomTotal, models.PriceBasisTaxInclusiveTotal, models.PriceBasisRoomNightly:
		return models.RoomInventoryMatchExact
	default:
		return models.RoomInventoryMatchPropertyLevelOnly
	}
}

// trySearchPageFallback searches for the hotel on the Google Hotels search
// page to extract its price data. The search page embeds hotel data in
// AF_initDataCallback blocks (unlike the entity page which now defers them).
//
// This function searches by the location associated with the hotel ID,
// finds the specific hotel by matching its entity ID, and returns a room
// entry with the hotel's price from the search results. Every search's Google
// events go into the lookup's outcome; the one that supplies the target's
// Google-priced row settles it (#826 design rev 6).
func trySearchPageFallback(ctx context.Context, opts RoomSearchOptions, google *googleOutcome) ([]RoomType, string) {
	if opts.Location == "" {
		return nil, ""
	}

	searchOpts := roomFallbackSearchOptions(opts)

	// Try multiple location candidates extracted from the hint (e.g.
	// "Hotel Lutetia, Paris" yields ["Paris", "Hotel Lutetia Paris"]).
	client := DefaultClient()
	var result *models.HotelSearchResult
	var resultCall googleCall
	for _, cand := range locationCandidates(opts.Location, opts.LocationKind) {
		searchOpts.Scope = cand.scope
		r, call, err := searchHotelsCall(ctx, client, cand.query, searchOpts)
		if err == nil && len(r.Hotels) > 0 {
			result, resultCall = r, call
			break
		}
		google.merge(call, false)
	}
	if result == nil {
		return nil, ""
	}

	// Find target hotel by ID first, then by name as fallback.
	// Google Hotels uses different ID formats on the search page vs
	// the entity page, so strict ID matching often fails for raw IDs
	// passed from the CLI or MCP tools.
	var hotel *models.HotelResult
	for i := range result.Hotels {
		if result.Hotels[i].HotelID == opts.HotelID {
			hotel = &result.Hotels[i]
			break
		}
	}
	if hotel == nil {
		// ID matching failed — try name matching using the location hint.
		// The location often contains the hotel name (e.g. "Hotel Lutetia Paris")
		// which can be used as a fuzzy match query.
		hotel = findBestNameMatch(result.Hotels, opts.Location)
	}
	// Only a price from Google itself is Google's data; a row matched by its
	// Google ID but priced by Booking settles nothing.
	google.merge(resultCall, hotel != nil && googlePriced(*hotel))
	if hotel == nil {
		return nil, ""
	}
	return searchPageRooms(hotel, opts.Currency), hotel.Name
}

// searchPageRooms turns the hotel matched on the Google search page into room
// entries: the headline price plus one entry per other priced source.
func searchPageRooms(hotel *models.HotelResult, defaultCurrency string) []RoomType {
	var rooms []RoomType
	// Exactly one bookable price is promoted to room-level: the dated,
	// occupancy-specific search price (roomFallbackSearchOptions carries
	// CheckIn/CheckOut/Guests) is the real nightly rate for the requested
	// stay, not a property lead-in. Tagged "similar" (not "exact") because the
	// search response gives a rate without a nameable room identity — mirroring
	// the Agoda fix (PR #289). Only one entry is promoted: emitting the whole
	// identity-less price ladder as room-level would trip the multi-provider-
	// mixed completeness flag and re-block the offer. The headline price is
	// preferred when present; otherwise the cheapest partner price (which is
	// where the real search-page price usually lives) is promoted instead.
	roomLevelEmitted := false
	if hotel.Price > 0 {
		currency := hotel.Currency
		if currency == "" {
			currency = defaultCurrency
		}
		rooms = append(rooms, RoomType{
			Name:            "Standard Room",
			Price:           hotel.Price,
			NightlyPrice:    hotel.Price,
			Currency:        currency,
			Provider:        providerFromSources(hotel),
			ProviderURL:     hotel.BookingURL,
			Source:          cmp.Or(headlineSource(hotel), "unknown"),
			MatchConfidence: models.RoomInventoryMatchSimilar,
		})
		roomLevelEmitted = true
	}

	// Find the cheapest priced partner source to promote when there is no
	// headline price, so the real Google search-page rate still reaches the
	// booking-ready gate.
	cheapestIdx := -1
	if !roomLevelEmitted {
		for i, src := range hotel.Sources {
			if src.Price > 0 && (cheapestIdx == -1 || src.Price < hotel.Sources[cheapestIdx].Price) {
				cheapestIdx = i
			}
		}
	}

	// Add provider prices as separate "room" entries. The promoted entry is
	// room-level "similar"; the rest stay property-level (their value is the
	// partner URL, and promoting more than one identity-less price trips the
	// completeness re-block).
	for i, src := range hotel.Sources {
		if src.Price > 0 && src.Price != hotel.Price {
			currency := src.Currency
			if currency == "" {
				currency = defaultCurrency
			}
			match := models.RoomInventoryMatchPropertyLevelOnly
			nightly := 0.0
			if i == cheapestIdx {
				match = models.RoomInventoryMatchSimilar
				nightly = src.Price
			}
			rooms = append(rooms, RoomType{
				Name:            "Standard Room",
				Price:           src.Price,
				NightlyPrice:    nightly,
				Currency:        currency,
				Provider:        src.Provider,
				ProviderURL:     src.BookingURL,
				Source:          src.Provider, // already a trvl tag: the search wrote it
				MatchConfidence: match,
			})
		}
	}

	return rooms
}

// googlePriced reports whether a search row carries a price from Google.
func googlePriced(h models.HotelResult) bool {
	for _, src := range h.Sources {
		if src.Provider == "google_hotels" && src.Price > 0 {
			return true
		}
	}
	return false
}

func roomFallbackSearchOptions(opts RoomSearchOptions) HotelSearchOptions {
	guests := opts.Guests
	if guests <= 0 {
		guests = 2
	}
	return HotelSearchOptions{
		CheckIn:      opts.CheckIn,
		CheckOut:     opts.CheckOut,
		Guests:       guests,
		ChildrenAges: append([]int(nil), opts.ChildrenAges...),
		Rooms:        opts.Rooms,
		Currency:     opts.Currency,
		MaxPages:     1, // Single page — just need to find the target hotel.
	}
}

// providerFromSources returns the provider display name from the first source
// entry, or "Google Hotels" as the default.
// headlineSource is the trvl tag of the quote behind h.Price, or "".
func headlineSource(h *models.HotelResult) string {
	if h.HeadlineProvider != "" {
		return h.HeadlineProvider
	}
	if len(h.Sources) > 0 {
		return h.Sources[0].Provider
	}
	return ""
}

// providerFromSources names the provider of the headline quote for display,
// the same quote headlineSource tags.
func providerFromSources(h *models.HotelResult) string {
	if s := headlineSource(h); s != "" {
		return displayProvider(s)
	}
	return "Google Hotels"
}

// displayProvider converts internal provider identifiers (e.g. "google_hotels")
// to human-readable names (e.g. "Google Hotels").
func displayProvider(p string) string {
	switch p {
	case "google_hotels":
		return "Google Hotels"
	default:
		return p
	}
}

// mergeRoomTypes combines Google and Booking room lists. Booking rooms with
// richer data (descriptions, amenities) are preferred when a room name matches.
// Non-matching Booking rooms are appended to the result.
func mergeRoomTypes(google, booking []RoomType) []RoomType {
	if len(booking) == 0 {
		return google
	}
	if len(google) == 0 {
		return booking
	}

	// Index Google rooms by lowercase name for matching.
	googleByName := make(map[string]int, len(google))
	for i, r := range google {
		key := strings.ToLower(strings.TrimSpace(r.Name))
		googleByName[key] = i
	}

	merged := make([]RoomType, len(google))
	copy(merged, google)

	matched := make(map[string]bool)

	for _, br := range booking {
		bKey := strings.ToLower(strings.TrimSpace(br.Name))
		if gi, found := googleByName[bKey]; found {
			// Merge: enrich Google room with Booking data. Start from the
			// room as merged so far, so a second Booking rate for the same
			// room adds its quote instead of replacing the first (#828). The
			// Google room's own quote goes in once, from the original room.
			enriched := merged[gi]
			if !matched[bKey] {
				enriched.InventoryOptions = appendRoomInventoryOption(enriched.InventoryOptions, roomInventoryQuote(google[gi]))
			}
			enriched.InventoryOptions = appendRoomInventoryOption(enriched.InventoryOptions, roomInventoryQuote(br))
			if br.Description != "" && enriched.Description == "" {
				enriched.Description = br.Description
			}
			if br.BedType != "" && enriched.BedType == "" {
				enriched.BedType = br.BedType
			}
			if br.SizeM2 > 0 && enriched.SizeM2 == 0 {
				enriched.SizeM2 = br.SizeM2
			}
			if br.MaxGuests > 0 && enriched.MaxGuests == 0 {
				enriched.MaxGuests = br.MaxGuests
			}
			if len(br.Amenities) > 0 {
				enriched.Amenities = mergeStringSlices(enriched.Amenities, br.Amenities)
			}
			// One seller's quote per room: a priced Google room keeps its own
			// numbers and rate terms, and Booking's stay in InventoryOptions
			// above. Splicing them made the headline, the room watch, the
			// confidence tier and the readiness verdict each read a different
			// seller (#808, #823). An unpriced Google room takes Booking's whole
			// quote: price, seller, link and rate terms, its own replaced. Of
			// several Booking rates it adopts the first, unless a later one is
			// verified and can headline where the adopted one cannot.
			if !roomHasPrice(google[gi]) && roomHasPrice(br) &&
				(!roomHasPrice(enriched) || (!verifiedHeadline(roomInventoryQuote(enriched)) && verifiedHeadline(roomInventoryQuote(br)))) {
				enriched = adoptQuote(enriched, br)
			}
			merged[gi] = enriched
			matched[bKey] = true
		}
	}

	// Append unmatched Booking rooms (rooms only on Booking).
	for _, br := range booking {
		bKey := strings.ToLower(strings.TrimSpace(br.Name))
		if !matched[bKey] {
			merged = append(merged, br)
		}
	}

	return merged
}

// adoptQuote is an unpriced room taking the donor's whole quote by
// construction: every field is the donor's except the room's identity and the
// details merged into it. A field added to RoomType later follows the donor
// too, so a quote can never mix two sellers (#808, #823, #832 review).
func adoptQuote(room, donor RoomType) RoomType {
	adopted := donor
	adopted.Name = room.Name
	adopted.Description = room.Description
	adopted.BedType = room.BedType
	adopted.SizeM2 = room.SizeM2
	adopted.MaxGuests = room.MaxGuests
	adopted.Amenities = room.Amenities
	adopted.InventoryOptions = room.InventoryOptions
	return adopted
}

// roomSeller is the room's seller, or "Google Hotels" when it names none:
// only Google's entity-page and partner-price paths leave the seller blank.
// Every room and quote leaving this package names its seller through it.
func roomSeller(room RoomType) string {
	if s := strings.TrimSpace(room.Provider); s != "" {
		return s
	}
	return "Google Hotels"
}

// roomHasPrice reports whether a room carries any price of its own.
func roomHasPrice(r RoomType) bool {
	return r.Price > 0 || r.NightlyPrice > 0 || r.TotalPrice > 0
}

// hasVerifiedRoom reports whether any room already has a quote that is
// verified and can become the hotel headline (quoteCanHeadline): the room's own
// quote or one of its InventoryOptions. That is the bar SerpAPI and Agoda
// would otherwise be consulted to reach, so their quota is spent only when they
// can upgrade the result.
func hasVerifiedRoom(rooms []RoomType) bool {
	for _, r := range rooms {
		// The room's own quote must be able to headline too: a verified stay
		// total with no nightly amount is no reason to skip the fallbacks.
		if verifiedHeadline(roomInventoryQuote(r)) {
			return true
		}
		// A merged room keeps another seller's verified quote here; it
		// counts only if it can become the headline.
		for _, q := range r.InventoryOptions {
			if verifiedHeadline(q) {
				return true
			}
		}
	}
	return false
}

// verifiedHeadline reports whether a quote is verified and can headline.
func verifiedHeadline(q models.RoomInventoryQuote) bool {
	return q.PriceConfidence == models.PriceConfidenceVerified && quoteCanHeadline(q)
}

func roomInventoryQuote(room RoomType) models.RoomInventoryQuote {
	provider := roomSeller(room)
	confidence := strings.TrimSpace(room.MatchConfidence)
	if confidence == "" {
		confidence = models.RoomInventoryMatchExact
	}
	priceBasis := models.PriceBasisRoomNightly
	priceConfidence := models.PriceConfidenceRoomLevel
	if confidence == models.RoomInventoryMatchPropertyLevelOnly {
		priceBasis = models.PriceBasisLeadIn
		priceConfidence = models.PriceConfidenceUnverified
	} else if room.TotalPrice > 0 {
		priceBasis = models.PriceBasisRoomTotal
		if room.TaxesFeesIncluded != nil && *room.TaxesFeesIncluded {
			priceBasis = models.PriceBasisTaxInclusiveTotal
			priceConfidence = models.PriceConfidenceVerified
		}
	}
	nightly := room.NightlyPrice
	total := room.TotalPrice
	// Price is the nightly figure when no nightly rate is set, as the room
	// headline and roomNightlyPrice (mcp) read it, also beside a stay total.
	// A property-level lead-in beside a total is not a nightly rate.
	if nightly == 0 && (total == 0 || confidence != models.RoomInventoryMatchPropertyLevelOnly) {
		nightly = room.Price
	}
	return models.RoomInventoryQuote{
		Provider:           provider,
		Source:             room.Source,
		ProviderRoomName:   room.Name,
		ProviderRateName:   room.RatePlanName,
		ProviderURL:        room.ProviderURL,
		RateID:             room.RateID,
		MatchConfidence:    confidence,
		NightlyPrice:       nightly,
		TotalPrice:         total,
		TaxesAndFees:       room.TaxesAndFees,
		TaxesFeesIncluded:  room.TaxesFeesIncluded,
		Currency:           room.Currency,
		Refundable:         room.Refundable,
		FreeCancellation:   room.FreeCancellation,
		CancellationPolicy: room.CancellationPolicy,
		Board:              room.Board,
		BreakfastIncluded:  room.BreakfastIncluded,
		PriceBasis:         priceBasis,
		PriceConfidence:    priceConfidence,
	}
}

func appendRoomInventoryOption(options []models.RoomInventoryQuote, quote models.RoomInventoryQuote) []models.RoomInventoryQuote {
	if quote.Provider == "" && quote.ProviderRoomName == "" && quote.NightlyPrice == 0 && quote.TotalPrice == 0 {
		return options
	}
	key := quoteDisplayKey(quote)
	match, matches := -1, 0
	for i, existing := range options {
		if quoteDisplayKey(existing) != key || !sameRateTerms(existing, quote) {
			continue
		}
		// The same rate ID beats a record that merely leaves the ID out.
		if quote.RateID != "" && existing.RateID == quote.RateID {
			match, matches = i, 1
			break
		}
		match = i
		matches++
	}
	if matches > 1 {
		// The quote fits more than one listed rate and cannot say which: it
		// stays a separate option rather than being pinned to the wrong one
		// (#890 review).
		return append(options, quote)
	}
	if match < 0 {
		return append(options, quote)
	}
	// The same rate seen twice keeps the record that says it is verified, so
	// a duplicate never erases a verified rate, and keeps every rate term
	// either record knew, so a later rate can still be told apart. The slice
	// may be shared with a caller's room, so it is copied before any change.
	existing := options[match]
	kept, other := existing, quote
	if quote.PriceConfidence == models.PriceConfidenceVerified && existing.PriceConfidence != models.PriceConfidenceVerified {
		kept, other = quote, existing
	}
	if kept.RateID == "" {
		kept.RateID = other.RateID
	}
	if strings.TrimSpace(kept.Board) == "" {
		kept.Board = other.Board
	}
	if kept.BreakfastIncluded == nil {
		kept.BreakfastIncluded = other.BreakfastIncluded
	}
	if kept.RateID == existing.RateID && kept.Board == existing.Board && kept.BreakfastIncluded == existing.BreakfastIncluded && kept.PriceConfidence == existing.PriceConfidence {
		return options
	}
	out := append([]models.RoomInventoryQuote(nil), options...)
	out[match] = kept
	return out
}

// quoteDisplayKey is the part of a quote a traveller sees: seller, room, rate
// name, currency, prices and cancellation policy.
func quoteDisplayKey(q models.RoomInventoryQuote) string {
	return strings.ToLower(strings.Join([]string{
		q.Provider,
		q.ProviderRoomName,
		q.ProviderRateName,
		q.Currency,
		strings.TrimRight(strings.TrimRight(strconv.FormatFloat(q.NightlyPrice, 'f', 2, 64), "0"), "."),
		strings.TrimRight(strings.TrimRight(strconv.FormatFloat(q.TotalPrice, 'f', 2, 64), "0"), "."),
		q.CancellationPolicy,
	}, "|"))
}

// sameRateTerms: quotes with matching display fields are one rate unless both
// state a term and the terms differ: rate ID (opaque, compared exactly), board
// (text, case ignored) or whether breakfast is included. A side that leaves a
// term out cannot tell the rates apart on it (#890).
func sameRateTerms(a, b models.RoomInventoryQuote) bool {
	if a.RateID != "" && b.RateID != "" && a.RateID != b.RateID {
		return false
	}
	ab, bb := strings.TrimSpace(a.Board), strings.TrimSpace(b.Board)
	if ab != "" && bb != "" && !strings.EqualFold(ab, bb) {
		return false
	}
	if a.BreakfastIncluded != nil && b.BreakfastIncluded != nil && *a.BreakfastIncluded != *b.BreakfastIncluded {
		return false
	}
	return true
}
