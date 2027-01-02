package hotels

import (
	"context"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/MikkoParkkola/trvl/internal/models"
	"github.com/MikkoParkkola/trvl/internal/serpapi"
)

// fetchRoomAvailability is the seam used to drill into a single hotel's
// room-level inventory. Tests set it to a deterministic offline stub. It is
// declared nil (not initialized to GetRoomAvailabilityWithOpts) to avoid a
// package-level initialization cycle: the drill-down transitively references
// core search, which references this enrichment. enrichHotelRooms falls back to
// GetRoomAvailabilityWithOpts when the seam is unset.
var fetchRoomAvailability func(ctx context.Context, opts RoomSearchOptions) (*RoomAvailability, error)

// IsBookingRoomsURL reports whether the room fetch accepts u as a Booking.com
// page: an https URL on booking.com. Any other makes it refuse the lookup.
func IsBookingRoomsURL(u string) bool {
	return bookingHostAllowed(u, bookingCookieSite)
}

// BookingSourceURL returns the Booking.com hotel page from a result's booking
// source when it is an https booking.com URL; the room fetch refuses any
// other, which would fail the whole lookup. It deliberately ignores
// HotelResult.BookingURL, a display link that may be city-level and is not a
// per-hotel detail page suitable for room drill-down.
func BookingSourceURL(h models.HotelResult) string {
	for _, s := range h.Sources {
		// The search tags SearchBooking results "booking.com"; the provider
		// runtime writes its config ID, "booking".
		if (s.Provider == "booking" || s.Provider == "booking.com") && IsBookingRoomsURL(s.BookingURL) {
			return s.BookingURL
		}
	}
	return ""
}

// roomTypeToModelRoom converts an internal RoomType (the drill-down shape) into
// the models.Room carried on a HotelResult. It maps the price-trust fields so a
// tax-inclusive room is surfaced as a verified all-in rate, and a pre-tax room
// stays room-level.
func roomTypeToModelRoom(rt RoomType) models.Room {
	inclusive := rt.TaxesFeesIncluded != nil && *rt.TaxesFeesIncluded

	priceConfidence := models.PriceConfidenceRoomLevel
	priceBasis := models.PriceBasisRoomNightly
	if inclusive {
		priceConfidence = models.PriceConfidenceVerified
		priceBasis = models.PriceBasisTaxInclusiveTotal
	}

	return models.Room{
		Name:               rt.Name,
		Price:              rt.Price,
		NightlyPrice:       rt.NightlyPrice,
		TotalPrice:         rt.TotalPrice,
		TaxesAndFees:       rt.TaxesAndFees,
		TaxesFeesIncluded:  rt.TaxesFeesIncluded,
		Currency:           rt.Currency,
		Provider:           rt.Provider,
		ProviderURL:        rt.ProviderURL,
		Source:             rt.Source,
		RateID:             rt.RateID,
		RatePlanName:       rt.RatePlanName,
		MatchConfidence:    rt.MatchConfidence,
		PriceBasis:         priceBasis,
		PriceConfidence:    priceConfidence,
		SizeM2:             rt.SizeM2,
		MaxGuests:          rt.MaxGuests,
		BedType:            rt.BedType,
		Amenities:          rt.Amenities,
		FreeCancellation:   rt.FreeCancellation != nil && *rt.FreeCancellation,
		Refundable:         rt.Refundable,
		CancellationPolicy: rt.CancellationPolicy,
		BreakfastIncluded:  rt.BreakfastIncluded != nil && *rt.BreakfastIncluded,
		Board:              rt.Board,
		Description:        rt.Description,
	}
}

// hotelHasVerifiedRoom reports whether a hotel already carries a verified
// (tax-inclusive) room-level price — e.g. from Agoda's city search — so room
// enrichment never clobbers a stronger existing price.
func hotelHasVerifiedRoom(h models.HotelResult) bool {
	return len(h.RoomTypes) > 0 && h.RoomTypes[0].PriceConfidence == models.PriceConfidenceVerified
}

// hotelRoomsDoneBy is how long after a hotel search began its room step stops,
// so the list is on screen within ten seconds. A variable for tests.
var hotelRoomsDoneBy = 9 * time.Second

// canAskForRooms reports whether any source can name rooms and prices for h:
// its Booking.com page, SerpAPI when a key is set and the row has a Google Maps
// ID (the lookup passes no name, and another site's plain number would be taken
// for some other hotel's), or the Google room-detail relay when configured, which cannot price children and is not asked after
// Google refused this search: it would be the same question by another route. Agoda is not among them:
// the search already asked it, and its rows arrive with their rooms.
func canAskForRooms(h models.HotelResult, opts HotelSearchOptions) bool {
	_, notGoogles := serpapi.GoogleMapsDataCID(h.HotelID)
	return BookingSourceURL(h) != "" ||
		(strings.TrimSpace(serpapiAPIKeyFunc()) != "" && notGoogles == nil && models.IsGoogleHotelID(h.HotelID)) ||
		(googleRoomDetailConfigured() && len(opts.ChildrenAges) == 0 && !opts.googleRefused)
}

// enrichHotelRooms drills into the top ranked hotels to attach real
// room-level pricing, mirroring enrichHotelAmenities. It is opt-in
// (opts.EnrichRooms) and asks only for hotels a source can answer for. Hotels
// that already carry a verified room price are left untouched. It returns at
// the deadline with the rooms that have arrived; the other hotels keep their
// list price and its own confidence label.
func enrichHotelRooms(ctx context.Context, hotels []models.HotelResult, opts HotelSearchOptions, deadline time.Time) []models.HotelResult {
	const limit = 5 // hotels, all asked at once
	var indices []int
	for i := range hotels {
		if hotels[i].HotelID != "" && !hotelHasVerifiedRoom(hotels[i]) && len(indices) < limit && canAskForRooms(hotels[i], opts) {
			indices = append(indices, i)
		}
	}
	if len(indices) == 0 || !time.Now().Before(deadline) {
		return hotels
	}
	askCtx, cancel := context.WithDeadline(ctx, deadline)
	defer cancel()

	type result struct {
		index      int
		rooms      []models.Room
		candidates []models.Room // rooms plus each seller's quote, for the headline
	}

	fetch := fetchRoomAvailability
	if fetch == nil {
		fetch = GetRoomAvailabilityWithOpts
	}

	// Buffered, so a lookup that outlives the deadline can still finish.
	results := make(chan result, len(indices))
	for _, idx := range indices {
		ask := RoomSearchOptions{
			HotelID:       hotels[idx].HotelID,
			CheckIn:       opts.CheckIn,
			CheckOut:      opts.CheckOut,
			Currency:      opts.Currency,
			Guests:        opts.Guests,
			ChildrenAges:  slices.Clone(opts.ChildrenAges), // may outlive the search
			Rooms:         opts.Rooms,
			BookingURL:    BookingSourceURL(hotels[idx]),
			searchRow:     true,
			googleRefused: opts.googleRefused,
		}
		go func() {
			got := result{index: idx}
			defer func() { results <- got }()
			av, err := fetch(askCtx, ask)
			if err != nil || av == nil {
				return
			}
			for _, rt := range av.Rooms {
				got.rooms = append(got.rooms, roomTypeToModelRoom(rt))
				got.candidates = append(got.candidates, roomTypeToModelRoom(rt))
				for _, q := range rt.InventoryOptions {
					got.candidates = append(got.candidates, quoteCandidate(q))
				}
			}
		}()
	}

	conv := trustConverter(askCtx) // results are read one at a time below
	for range indices {
		var r result
		select {
		case r = <-results:
		case <-askCtx.Done():
			select {
			case r = <-results: // arrived just in time
			default:
				return hotels
			}
		}
		if len(r.rooms) == 0 {
			continue
		}
		hotels[r.index].RoomTypes = r.rooms
		// Feed the strongest drilled room into the price sources so the
		// verified room price can win the headline when the caller re-runs
		// FinalizeHotelPriceTrust (the "verified leads" rule).
		if src, ok := bestRoomSource(r.candidates, opts.Currency, conv); ok {
			hotels[r.index].Sources = append(hotels[r.index].Sources, src)
		}
	}

	return hotels
}

// bestRoomSource builds a PriceSource from the strongest drilled room (highest
// price-confidence tier, then cheapest nightly within tier) so a verified,
// all-in room price can become the headline. Returns false when no room carries
// a usable price.
//
// Within a tier, amounts are compared in currency, the search's requested
// currency: a room in another currency is converted with conv first (#829).
// Two rooms whose amounts cannot be put in one currency are not compared at
// all: a room comparable in currency ranks ahead, and otherwise the first in
// order stays. The source keeps the room's own price and currency.
func bestRoomSource(rooms []models.Room, currency string, conv func(amount float64, from, to string) (float64, bool)) (models.PriceSource, bool) {
	want := strings.ToUpper(strings.TrimSpace(currency))
	var pick models.Room
	var pickRank headlineRank
	have := false
	for _, candidate := range rooms {
		if roomHeadlinePrice(candidate) <= 0 {
			continue
		}
		r := rankForHeadline(candidate, want, conv)
		if !have || r.outranks(pickRank) {
			pick, pickRank, have = candidate, r, true
		}
	}
	if !have {
		return models.PriceSource{}, false
	}
	return priceSourceForRoom(pick), true
}

// headlineRank is how bestRoomSource orders candidate rooms.
type headlineRank struct {
	tier   int     // price-confidence tier, higher wins
	price  float64 // nightly amount, in unit
	unit   string  // currency of price
	inWant bool    // price is in the requested currency
}

// rankForHeadline converts a room's nightly amount into the requested
// currency when conv can, so rooms quoted in different currencies compare.
func rankForHeadline(room models.Room, want string, conv func(amount float64, from, to string) (float64, bool)) headlineRank {
	nightly := roomHeadlinePrice(room)
	unit := strings.ToUpper(strings.TrimSpace(room.Currency))
	r := headlineRank{tier: priceConfidenceRank(room.PriceConfidence), price: nightly, unit: unit}
	if want == "" {
		return r
	}
	if unit == want {
		r.inWant = true
		return r
	}
	if unit == "" || conv == nil {
		return r
	}
	if v, ok := conv(nightly, unit, want); ok && v > 0 && !math.IsInf(v, 0) && !math.IsNaN(v) {
		r.price, r.unit, r.inWant = v, want, true
	}
	return r
}

// outranks reports whether r should replace other as the headline.
// Unconvertible prices are compared only when both carry the same
// named currency.
func (r headlineRank) outranks(other headlineRank) bool {
	if r.tier != other.tier {
		return r.tier > other.tier
	}
	if r.inWant != other.inWant {
		return r.inWant
	}
	return r.unit != "" && r.unit == other.unit && r.price < other.price
}

// priceSourceForRoom builds the hotel's PriceSource from the chosen room.
func priceSourceForRoom(best models.Room) models.PriceSource {
	// The fetching trvl provider is credited; the room's Provider field is
	// the seller it reported (#808).
	provider := best.Source
	if provider == "" {
		provider = "unknown"
	}
	seller := best.Provider
	if sameProvider(seller, provider) {
		seller = "" // the fetcher sold it itself ("Google Hotels" for google_hotels)
	}
	return models.PriceSource{
		Provider:        provider,
		Seller:          seller,
		Price:           roomHeadlinePrice(best),
		Currency:        best.Currency,
		BookingURL:      best.ProviderURL,
		PriceBasis:      best.PriceBasis,
		PriceConfidence: best.PriceConfidence,
		RetrievedAt:     time.Now(),
	}
}

// quoteCandidate turns one seller's inventory quote into a headline candidate.
// A merged room keeps one seller's numbers, so another seller's quote (say a
// verified Booking rate on a Google-priced room) competes on its own, credited
// to its own seller and fetcher. Price stays 0: a quote with only a stay total
// has no nightly rate to headline.
func quoteCandidate(q models.RoomInventoryQuote) models.Room {
	return models.Room{
		Name:            q.ProviderRoomName,
		NightlyPrice:    q.NightlyPrice,
		TotalPrice:      q.TotalPrice,
		Currency:        q.Currency,
		Provider:        q.Provider,
		ProviderURL:     q.ProviderURL,
		Source:          q.Source,
		PriceBasis:      q.PriceBasis,
		PriceConfidence: q.PriceConfidence,
	}
}

// quoteCanHeadline reports whether a quote carries a nightly amount the
// headline can use: the one rule both headline selection and hasVerifiedRoom
// apply to inventory quotes.
func quoteCanHeadline(q models.RoomInventoryQuote) bool {
	return roomHeadlinePrice(quoteCandidate(q)) > 0
}

// sameProvider reports whether a seller name is the provider tag itself,
// written for display: "Google Hotels" is google_hotels, "Booking.com" is
// booking.com.
func sameProvider(seller, tag string) bool {
	return strings.EqualFold(strings.ReplaceAll(strings.TrimSpace(seller), " ", "_"), tag)
}

// roomHeadlinePrice is the per-night price a room contributes to the headline:
// the nightly rate when present, otherwise the room's single price field.
func roomHeadlinePrice(rm models.Room) float64 {
	if rm.NightlyPrice > 0 {
		return rm.NightlyPrice
	}
	return rm.Price
}
