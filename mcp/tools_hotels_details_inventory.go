package mcp

import (
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/MikkoParkkola/trvl/internal/hotels"
	"github.com/MikkoParkkola/trvl/internal/models"
	"github.com/MikkoParkkola/trvl/internal/providers"
)

func accommodationOffersFromRooms(hotel models.HotelResult, rooms []hotels.RoomType, need models.AccommodationNeed, checkedAt time.Time) []models.AccommodationOffer {
	return offersOf(leadingRates(hotel, rooms, need, checkedAt))
}

// leadingRates judges every rate of every room and returns, room by room, the
// one that leads (compareJudged).
func leadingRates(hotel models.HotelResult, rooms []hotels.RoomType, need models.AccommodationNeed, checkedAt time.Time) []judgedRate {
	groups := groupRoomsByInventoryIdentity(rooms, need, checkedAt)
	currency := comparisonCurrency(need.Currency, hotel.Currency, groups)
	nights := float64(knownStayNights(need.CheckIn, need.CheckOut))
	leading := make([]judgedRate, 0, len(groups))
	sameID := make(map[string]int, len(groups))
	for _, group := range groups {
		sameID[offerIDForRoom(hotel, canonicalRoomKey(group.selectedRoom.OwnFacts()))]++
	}
	judge := func(group roomInventoryGroup, selectedQuote models.RoomInventoryQuote) judgedRate {
		sharedID := sameID[offerIDForRoom(hotel, canonicalRoomKey(group.selectedRoom.OwnFacts()))] > 1
		return judgeGroupQuote(hotel, group, selectedQuote, need, currency, nights, checkedAt, sharedID)
	}
	for _, group := range groups {
		rates := make([]judgedRate, len(group.quotes))
		for i, quote := range group.quotes {
			rates[i] = judge(group, quote)
		}
		if len(rates) > 0 {
			lead := slices.MinFunc(rates, compareJudged)
			lead.sourceIdx = group.sourceIdx
			leading = append(leading, lead)
		}
	}
	return leading
}

// offerForQuote assembles the offer a group's quote would show. It fills the
// offer field by field (not as one literal) so a single builder serves both
// the ranking inside leadingRates and the rate trim, which rank by the same
// judge. own marks the quote the room leads with: only that one borrows the
// room's link and price trust (#823). sharedID folds two same-named rooms onto
// one id so room order cannot change it.
func offerForQuote(hotel models.HotelResult, group roomInventoryGroup, q models.RoomInventoryQuote, need models.AccommodationNeed, checkedAt time.Time, sharedID bool) models.AccommodationOffer {
	room := group.selectedRoom
	own := quoteIsRoomsRate(q, room)
	basis, confidence := q.PriceBasis, q.PriceConfidence
	if own {
		roomBasis, roomConfidence := roomPriceTrust(room)
		basis = firstNonEmpty(basis, roomBasis)
		confidence = firstNonEmpty(confidence, roomConfidence)
	}
	id := offerIDForRoom(hotel, canonicalRoomKey(room.OwnFacts()))
	if sharedID {
		id = offerIDForRoom(hotel, group.key)
	}
	adults, children := roomOccupancyEvidence(room, need)
	var o models.AccommodationOffer
	o.PropertyName = hotel.Name
	o.PropertyID = hotel.HotelID
	o.OfferID = id
	o.AccommodationType = offerAccommodationType(hotel, need)
	o.RoomName = canonicalRoomName(room)
	o.Provider = firstNonEmpty(q.Provider, room.Provider)
	o.ProviderURL = offerProviderURL(q, room, own)
	o.OccupancyAdults = adults
	o.OccupancyChildren = children
	o.Rooms = need.Rooms
	o.Amenities = append([]string(nil), room.Amenities...)
	o.NightlyPrice = q.NightlyPrice
	o.TotalPrice = q.TotalPrice
	o.TaxesAndFees = q.TaxesAndFees
	o.TaxesFeesIncluded = q.TaxesFeesIncluded
	o.Currency = q.Currency
	o.PriceBasis = basis
	o.PriceConfidence = confidence
	o.CheckedAt = q.CheckedAt
	o.Freshness = firstNonEmpty(q.Freshness, models.ClassifyFreshness(firstNonEmpty(q.Provider, room.Provider), checkedAt, checkedAt))
	o.CancellationPolicy = q.CancellationPolicy
	o.Refundable = q.Refundable
	o.FreeCancellation = q.FreeCancellation
	o.Board = q.Board
	o.BreakfastIncluded = q.BreakfastIncluded
	o.InventoryCompleteness = inventoryCompleteness(group.quotes)
	o.InventoryOptions = group.quotes
	o = normalizeOfferCurrency(o, need.Currency)
	o.BookingURLKind = models.ClassifyBookingURL(o.Provider, o.ProviderURL)
	return o
}

// judgeGroupQuote ranks one quote of a group, the same judgement leadingRates
// makes. The rank does not depend on the offer id, so a caller that only needs
// the order may leave sharedID false.
func judgeGroupQuote(hotel models.HotelResult, group roomInventoryGroup, q models.RoomInventoryQuote, need models.AccommodationNeed, currency string, nights float64, checkedAt time.Time, sharedID bool) judgedRate {
	offer := offerForQuote(hotel, group, q, need, checkedAt, sharedID)
	return judgeRate(models.EvaluateAccommodationOffer(need, offer, checkedAt), q, group.key, currency, nights)
}

// leadingRoomIndices are the positions in the leads' rooms slice that feed the
// group whose rate is best overall (compareJudged) -- the rooms behind
// verified_rate, which a budget cut must not drop. Empty when no lead has a
// comparable quote, so the cut then falls back to price alone.
func leadingRoomIndices(leads []judgedRate) []int {
	if len(leads) == 0 {
		return nil
	}
	return slices.MinFunc(leads, compareJudged).sourceIdx
}

// judgeRoomQuotes ranks every rate of one room that lists its own, in
// InventoryOptions order (1:1), so a rate trim can keep the leader and drop the
// worst by the same judge leadingRates uses.
func judgeRoomQuotes(hotel models.HotelResult, room hotels.RoomType, need models.AccommodationNeed, checkedAt time.Time) []judgedRate {
	group := roomInventoryGroup{key: roomGroupKey(room), selectedRoom: room,
		quotes: roomInventoryQuotes(room, need, checkedAt)}
	currency := comparisonCurrency(need.Currency, hotel.Currency, []roomInventoryGroup{group})
	nights := float64(knownStayNights(need.CheckIn, need.CheckOut))
	rates := make([]judgedRate, len(group.quotes))
	for i, q := range group.quotes {
		rates[i] = judgeGroupQuote(hotel, group, q, need, currency, nights, checkedAt, false)
	}
	return rates
}

// offerProviderURL is the selected quote's link; only the room's own rate
// falls back to the room's link. The hotel's booking link is never used: it
// can belong to another seller (#832 review).
func offerProviderURL(q models.RoomInventoryQuote, room hotels.RoomType, own bool) string {
	if !own {
		return q.ProviderURL
	}
	return firstNonEmpty(q.ProviderURL, room.ProviderURL)
}

// convertRateFunc is a package seam so tests can avoid the live FX feed.
var convertRateFunc = providers.ConvertRate

// normalizeOfferCurrency converts an offer's price fields into the requested
// currency using live FX rates (ECB via Frankfurter, with hardcoded
// fallbacks). Providers such as HousingAnywhere occasionally return a foreign
// currency (USD) even when the request asked for EUR; without this the
// criteria evaluator rejects the offer for missing_criteria:["currency"] even
// though the price is otherwise usable. Conversion only happens when a rate is
// available — if none is, the offer keeps its original currency and the
// evaluator still flags it, so we never relabel a price we could not convert.
func normalizeOfferCurrency(offer models.AccommodationOffer, want string) models.AccommodationOffer {
	want = strings.ToUpper(strings.TrimSpace(want))
	have := strings.ToUpper(strings.TrimSpace(offer.Currency))
	if want == "" || have == "" || have == want {
		return offer
	}
	rate, ok := convertRateFunc(have, want)
	if !ok {
		return offer
	}
	offer.NightlyPrice *= rate
	offer.TotalPrice *= rate
	offer.TaxesAndFees *= rate
	offer.Currency = want
	offer.Warnings = appendUniqueStringMCP(offer.Warnings, "currency_normalized")
	return offer
}

type roomInventoryGroup struct {
	key          string
	selectedRoom hotels.RoomType
	quotes       []models.RoomInventoryQuote
	// sourceIdx are the positions in the caller's rooms slice that feed this
	// group, so a budget cut can protect the rooms behind the leading rate.
	sourceIdx []int
}

// roomGroupKey keeps the rates of one fetched source together. Rooms of two
// sources are joined in internal/hotels, where beds, sizes and views are
// compared, and never here. A hotel-level price names no room to keep apart.
// Only the seller's own facts count: a copied bed must not split two rates.
func roomGroupKey(room hotels.RoomType) string {
	own := room.OwnFacts()
	key := canonicalRoomKey(own)
	if key == "" {
		key = sellerKey(own.Provider) + "|"
	} else if own.MatchConfidence == models.RoomInventoryMatchPropertyLevelOnly {
		return key
	}
	site := sellerKey(own.Source)
	if site == "" { // a search row can lack it: its seller is the site searched
		site = sellerKey(own.Provider)
	}
	return key + "|via:" + strings.ReplaceAll(site, " ", "_")
}

// roomSizes lists the sizes stated under each group key. Size splits a group
// only when there are two: a row that states none is no evidence of another
// room.
func roomSizes(rooms []hotels.RoomType) map[string]map[float64]bool {
	sizes := make(map[string]map[float64]bool)
	for _, room := range rooms {
		key, m2 := roomGroupKey(room), room.OwnFacts().SizeM2
		if m2 <= 0 || strings.HasPrefix(key, "property|") {
			continue
		}
		if sizes[key] == nil {
			sizes[key] = make(map[float64]bool)
		}
		sizes[key][m2] = true
	}
	return sizes
}

func groupRoomsByInventoryIdentity(rooms []hotels.RoomType, need models.AccommodationNeed, checkedAt time.Time) []roomInventoryGroup {
	groups := make([]roomInventoryGroup, 0, len(rooms))
	byKey := make(map[string]int, len(rooms))
	sizes := roomSizes(rooms)
	for pos, room := range rooms {
		if comparableRoomPrice(room) <= 0 || room.Currency == "" {
			continue
		}
		key := roomGroupKey(room)
		if m2 := room.OwnFacts().SizeM2; m2 > 0 && len(sizes[key]) > 1 {
			key += fmt.Sprintf("|size:%g", m2)
		}
		quotes := roomInventoryQuotes(room, need, checkedAt)
		if len(quotes) == 0 {
			continue
		}
		if idx, ok := byKey[key]; ok {
			group := &groups[idx]
			group.quotes = appendRoomInventoryQuotes(group.quotes, quotes...)
			group.sourceIdx = append(group.sourceIdx, pos)
			if roomInventoryRoomRank(room) > roomInventoryRoomRank(group.selectedRoom) ||
				(roomInventoryRoomRank(room) == roomInventoryRoomRank(group.selectedRoom) && comparableRoomPrice(room) < comparableRoomPrice(group.selectedRoom)) {
				group.selectedRoom = room
			}
			continue
		}
		byKey[key] = len(groups)
		groups = append(groups, roomInventoryGroup{
			key:          key,
			selectedRoom: room,
			quotes:       appendRoomInventoryQuotes(nil, quotes...),
			sourceIdx:    []int{pos},
		})
	}
	return groups
}

func roomInventoryQuotes(room hotels.RoomType, need models.AccommodationNeed, checkedAt time.Time) []models.RoomInventoryQuote {
	if len(room.InventoryOptions) > 0 {
		out := make([]models.RoomInventoryQuote, 0, len(room.InventoryOptions))
		for _, quote := range room.InventoryOptions {
			out = append(out, completeRoomInventoryQuote(quote, room, need, checkedAt))
		}
		return out
	}
	return []models.RoomInventoryQuote{roomInventoryQuoteFromRoom(room, need, checkedAt)}
}

// holdsRate reports whether a listed room already shows the rate of a search
// row, under its headline or as a joined seller's quote. Sizes more than a
// tenth apart are two rooms, whatever they cost.
func holdsRate(have, found hotels.RoomType) bool {
	if a, b := have.SizeM2, found.SizeM2; a > 0 && b > 0 && math.Abs(a-b) > max(a, b)/10 {
		return false
	}
	return slices.ContainsFunc(roomInventoryQuotes(have, models.AccommodationNeed{}, time.Time{}), func(q models.RoomInventoryQuote) bool {
		differ := func(a, b string) bool { return a != "" && b != "" && !strings.EqualFold(a, b) }
		deny := func(a, b *bool) bool { return a != nil && b != nil && *a != *b }
		return !deny(q.BreakfastIncluded, found.BreakfastIncluded) && !deny(q.Refundable, found.Refundable) &&
			!deny(q.FreeCancellation, found.FreeCancellation) && !deny(q.TaxesFeesIncluded, found.TaxesFeesIncluded) &&
			!differ(normalizeName(q.Board), normalizeName(found.Board)) &&
			(q.RateID == "" || found.RateID == "" || q.RateID == found.RateID) && !differ(q.CancellationPolicy, found.CancellationPolicy) &&
			sellerKey(q.Provider) == sellerKey(found.Provider) &&
			normalizeName(q.ProviderRoomName) == normalizeName(found.Name) &&
			normalizeName(q.ProviderRateName) == normalizeName(found.RatePlanName) &&
			strings.EqualFold(q.Currency, found.Currency) &&
			floatPricesEqual(roomInventoryQuotePrice(q), comparableRoomPrice(found)) &&
			q.MatchConfidence == roomMatchConfidence(found)
	})
}

func roomInventoryQuoteFromRoom(room hotels.RoomType, need models.AccommodationNeed, checkedAt time.Time) models.RoomInventoryQuote {
	basis, confidence := roomPriceTrust(room)
	occupancyAdults, occupancyChildren := roomOccupancyEvidence(room, need)
	return completeRoomInventoryQuote(models.RoomInventoryQuote{
		Provider:           room.Provider,
		ProviderRoomName:   room.Name,
		ProviderRateName:   room.RatePlanName,
		ProviderURL:        room.ProviderURL,
		RateID:             room.RateID,
		MatchConfidence:    room.MatchConfidence,
		NightlyPrice:       roomNightlyPrice(room),
		TotalPrice:         room.TotalPrice,
		TaxesAndFees:       room.TaxesAndFees,
		TaxesFeesIncluded:  room.TaxesFeesIncluded,
		Currency:           room.Currency,
		Refundable:         room.Refundable,
		FreeCancellation:   room.FreeCancellation,
		CancellationPolicy: room.CancellationPolicy,
		Board:              room.Board,
		BreakfastIncluded:  room.BreakfastIncluded,
		OccupancyAdults:    occupancyAdults,
		OccupancyChildren:  occupancyChildren,
		Rooms:              need.Rooms,
		PriceBasis:         basis,
		PriceConfidence:    confidence,
		CheckedAt:          checkedAt,
		Freshness:          models.ClassifyFreshness(room.Provider, checkedAt, checkedAt),
	}, room, need, checkedAt)
}

// completeRoomInventoryQuote fills a quote's gaps from its room. Only the
// rate the room leads with borrows seller-bound fields (link, prices,
// currency, taxes, price trust, rate terms): any other quote keeps its
// gaps empty, since an unknown term or currency is honest and a borrowed one
// mislabels the price (#823). Stay fields (room name, match, occupancy, rooms,
// check time) fill for every quote.
func completeRoomInventoryQuote(quote models.RoomInventoryQuote, room hotels.RoomType, need models.AccommodationNeed, checkedAt time.Time) models.RoomInventoryQuote {
	own := quoteIsRoomsRate(quote, room)
	if quote.Provider == "" {
		quote.Provider = room.Provider
	}
	if quote.ProviderRoomName == "" {
		quote.ProviderRoomName = room.Name
	}
	if quote.MatchConfidence == "" {
		quote.MatchConfidence = roomMatchConfidence(room)
	}
	if own {
		quote = fillSellerFields(quote, room)
	}
	if quote.OccupancyAdults == 0 && len(quote.OccupancyChildren) == 0 {
		quote.OccupancyAdults, quote.OccupancyChildren = roomOccupancyEvidence(room, need)
	}
	if quote.Rooms == 0 {
		quote.Rooms = need.Rooms
	}
	if quote.CheckedAt.IsZero() {
		quote.CheckedAt = checkedAt
	}
	if quote.Freshness == "" && !quote.CheckedAt.IsZero() {
		quote.Freshness = models.ClassifyFreshness(quote.Provider, quote.CheckedAt, checkedAt)
	}
	return quote
}

// quoteIsRoomsRate reports whether a quote is the very rate the room leads with,
// so that it may take the room's link and terms. One seller can have several
// rates for a room: whatever both state, from seller to price, has to agree.
func quoteIsRoomsRate(quote models.RoomInventoryQuote, room hotels.RoomType) bool {
	text := func(a, b string) bool { return a == "" || b == "" || normalizeName(a) == normalizeName(b) }
	price := func(a, b float64) bool { return a == 0 || b == 0 || floatPricesEqual(a, b) }
	term := func(a, b *bool) bool { return a == nil || b == nil || *a == *b }
	night := roomNightlyPrice(room)
	if night == 0 && roomMatchConfidence(room) != models.RoomInventoryMatchPropertyLevelOnly {
		night = room.Price // a stay total, which no other night price matches
	}
	return term(quote.Refundable, room.Refundable) && term(quote.FreeCancellation, room.FreeCancellation) &&
		term(quote.BreakfastIncluded, room.BreakfastIncluded) && term(quote.TaxesFeesIncluded, room.TaxesFeesIncluded) &&
		text(quote.Board, room.Board) && text(quote.CancellationPolicy, room.CancellationPolicy) &&
		(quote.RateID == "" || room.RateID == "" || quote.RateID == room.RateID) && text(quote.Provider, room.Provider) &&
		text(quote.ProviderRateName, room.RatePlanName) && text(quote.Currency, room.Currency) &&
		price(quote.NightlyPrice, night) && price(quote.TotalPrice, room.TotalPrice)
}

func sellerKey(s string) string {
	return normalizeName(s)
}

// normalizeName lowercases a name and collapses its spacing, for seller and
// room-name matching alike.
func normalizeName(s string) string {
	return strings.ToLower(strings.Join(strings.Fields(s), " "))
}

// fillSellerFields fills a quote's seller-bound gaps from its own seller's room.
func fillSellerFields(quote models.RoomInventoryQuote, room hotels.RoomType) models.RoomInventoryQuote {
	if quote.Currency == "" {
		quote.Currency = room.Currency
	}
	if quote.ProviderURL == "" {
		quote.ProviderURL = room.ProviderURL
	}
	// A quote that disagrees with the room on one price is another rate.
	agree := func(a, b float64) bool { return a == 0 || b == 0 || floatPricesEqual(a, b) }
	if quote.NightlyPrice == 0 && agree(quote.TotalPrice, room.TotalPrice) {
		quote.NightlyPrice = roomNightlyPrice(room)
	}
	if quote.TotalPrice == 0 && agree(quote.NightlyPrice, roomNightlyPrice(room)) {
		quote.TotalPrice = room.TotalPrice
	}
	// Property-level rooms expose only a lead-in figure in room.Price, which is
	// not a nightly rate (roomNightlyPrice returns 0 for them). Preserve that
	// figure as a property-level total so the quote retains a price without
	// claiming a fabricated nightly rate; PriceBasis stays lead_in/unverified.
	if quote.TotalPrice == 0 && quote.NightlyPrice == 0 && room.Price > 0 &&
		roomMatchConfidence(room) == models.RoomInventoryMatchPropertyLevelOnly {
		quote.TotalPrice = room.Price
	}
	if quote.TaxesAndFees == 0 {
		quote.TaxesAndFees = room.TaxesAndFees
	}
	if quote.TaxesFeesIncluded == nil {
		quote.TaxesFeesIncluded = room.TaxesFeesIncluded
	}
	if quote.Refundable == nil {
		quote.Refundable = room.Refundable
	}
	if quote.FreeCancellation == nil {
		quote.FreeCancellation = room.FreeCancellation
	}
	if quote.CancellationPolicy == "" {
		quote.CancellationPolicy = room.CancellationPolicy
	}
	if quote.Board == "" {
		quote.Board = room.Board
	}
	if quote.BreakfastIncluded == nil {
		quote.BreakfastIncluded = room.BreakfastIncluded
	}
	basis, confidence := roomPriceTrust(room)
	quote.PriceBasis = firstNonEmpty(quote.PriceBasis, basis)
	quote.PriceConfidence = firstNonEmpty(quote.PriceConfidence, confidence)
	return quote
}

func appendRoomInventoryQuotes(existing []models.RoomInventoryQuote, quotes ...models.RoomInventoryQuote) []models.RoomInventoryQuote {
	for _, quote := range quotes {
		if roomInventoryQuotePrice(quote) <= 0 || quote.Currency == "" {
			continue
		}
		key := roomInventoryQuoteKey(quote)
		duplicate := false
		for i, current := range existing {
			if roomInventoryQuoteKey(current) == key {
				if compareSightings(quote, current) > 0 {
					existing[i] = quote
				}
				duplicate = true
				break
			}
		}
		if !duplicate {
			existing = append(existing, quote)
		}
	}
	return existing
}

func inventoryCompleteness(quotes []models.RoomInventoryQuote) string {
	if len(quotes) == 0 {
		return models.RoomInventoryCompletenessNoProviderInventory
	}
	propertyLevel := 0
	exact := 0
	sellers := make(map[string]bool)
	for _, quote := range quotes {
		sellers[sellerKey(quote.Provider)] = true
		switch quote.MatchConfidence {
		case models.RoomInventoryMatchPropertyLevelOnly:
			propertyLevel++
		case models.RoomInventoryMatchExact:
			exact++
		}
	}
	if propertyLevel == len(quotes) {
		return models.RoomInventoryCompletenessPropertyLevelOnly
	}
	if len(sellers) == 1 {
		return models.RoomInventoryCompletenessSingleProvider
	}
	if exact == len(quotes) {
		return models.RoomInventoryCompletenessMultiProviderExact
	}
	return models.RoomInventoryCompletenessMultiProviderMixed
}

func canonicalRoomKey(room hotels.RoomType) string {
	name := normalizeName(room.Name)
	if name == "" {
		return ""
	}
	if room.MatchConfidence == models.RoomInventoryMatchPropertyLevelOnly {
		return "property|" + name
	}
	parts := []string{"room", name}
	if bed := normalizeName(room.BedType); bed != "" {
		parts = append(parts, "bed:"+bed)
	}
	if room.MaxGuests > 0 {
		parts = append(parts, fmt.Sprintf("guests:%d", room.MaxGuests))
	}
	return strings.Join(parts, "|")
}

func canonicalRoomName(room hotels.RoomType) string {
	if strings.TrimSpace(room.Name) != "" {
		return strings.TrimSpace(room.Name)
	}
	return "Accommodation option"
}

func roomMatchConfidence(room hotels.RoomType) string {
	if strings.TrimSpace(room.MatchConfidence) != "" {
		return room.MatchConfidence
	}
	return models.RoomInventoryMatchExact
}

func roomInventoryRoomRank(room hotels.RoomType) int {
	basis, confidence := roomPriceTrust(room)
	return roomInventoryPriceRank(basis, confidence, roomMatchConfidence(room))
}

func roomInventoryPriceRank(basis, confidence, matchConfidence string) int {
	rank := 0
	switch matchConfidence {
	case models.RoomInventoryMatchExact:
		rank += 30
	case models.RoomInventoryMatchSimilar:
		rank += 20
	case models.RoomInventoryMatchPropertyLevelOnly:
		rank += 0
	default:
		rank += 10
	}
	switch confidence {
	case models.PriceConfidenceVerified:
		rank += 12
	case models.PriceConfidenceRoomLevel:
		rank += 8
	case models.PriceConfidenceUnverified:
		rank += 0
	}
	switch basis {
	case models.PriceBasisTaxInclusiveTotal:
		rank += 4
	case models.PriceBasisRoomTotal:
		rank += 3
	case models.PriceBasisRoomNightly:
		rank += 2
	}
	return rank
}

func roomInventoryQuotePrice(quote models.RoomInventoryQuote) float64 {
	if quote.TotalPrice > 0 {
		return quote.TotalPrice
	}
	return quote.NightlyPrice
}

// roomInventoryQuoteKey: equal keys are one rate listed twice. "No" and "not
// stated" differ, and a rate ID keeps its case.
func roomInventoryQuoteKey(quote models.RoomInventoryQuote) string {
	term := func(v *bool) string {
		if v == nil {
			return "|?"
		}
		return fmt.Sprintf("|%t", *v)
	}
	terms := term(quote.BreakfastIncluded) + term(quote.Refundable) + term(quote.FreeCancellation) + term(quote.TaxesFeesIncluded)
	return quote.RateID + terms + "|" + normalizeName(quote.Board) + "|" + strings.ToLower(strings.Join([]string{
		quote.Provider,
		quote.ProviderRoomName,
		quote.ProviderRateName,
		quote.Currency,
		fmt.Sprintf("%.2f", quote.NightlyPrice),
		fmt.Sprintf("%.2f", quote.TotalPrice),
		quote.CancellationPolicy,
	}, "|"))
}

func accommodationTypeFromHotelOptions(opts hotels.HotelSearchOptions) string {
	if opts.RoomType != "" {
		return accommodationTypeFromString(opts.RoomType)
	}
	if opts.PropertyType != "" {
		return accommodationTypeFromString(opts.PropertyType)
	}
	return ""
}

func accommodationTypeFromString(value string) string {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "hotel", "hotel_room", "hotel room":
		return models.AccommodationTypeHotelRoom
	case "apartment", "entire_home", "entire home", "entire_apartment", "vacation_rental":
		return models.AccommodationTypeEntireApartment
	case "private", "private_room", "private room":
		return models.AccommodationTypePrivateRoom
	case "shared", "shared_room", "shared room":
		return models.AccommodationTypeSharedRoom
	case "hostel", "hostel_bed", "hostel bed":
		return models.AccommodationTypeHostelBed
	case "villa":
		return models.AccommodationTypeVilla
	default:
		// Honest default: an unrecognized or missing type string maps to ""
		// (not evidenced), never a guessed "hotel_room". Callers decide what an
		// empty type means; none of them fabricate a match from it.
		return ""
	}
}

func offerAccommodationType(hotel models.HotelResult, need models.AccommodationNeed) string {
	if evidenceType := hotelAccommodationEvidenceType(hotel); evidenceType != "" {
		return evidenceType
	}
	if need.AccommodationType != "" {
		return need.AccommodationType
	}
	// No property-type evidence and the caller stated no preference: leave the
	// type empty rather than guessing "hotel_room". An unspecified field means
	// all types are allowed, and a missing value must read as missing.
	// EvaluateAccommodationOffer reports "" honestly as a not-evidenced field
	// instead of a fabricated match.
	return ""
}

func hotelAccommodationEvidenceType(hotel models.HotelResult) string {
	if hotel.PropertyType != "" {
		return accommodationTypeFromString(hotel.PropertyType)
	}
	if inferred := accommodationTypeFromString(models.InferHotelPropertyType(hotel)); inferred != "" && inferred != "unknown" {
		return inferred
	}
	return ""
}

func roomPriceTrust(room hotels.RoomType) (string, string) {
	basis := models.PriceBasisRoomNightly
	confidence := models.PriceConfidenceRoomLevel
	if roomMatchConfidence(room) == models.RoomInventoryMatchPropertyLevelOnly {
		return models.PriceBasisLeadIn, models.PriceConfidenceUnverified
	}
	if room.TotalPrice > 0 {
		basis = models.PriceBasisRoomTotal
		if room.TaxesFeesIncluded != nil && *room.TaxesFeesIncluded {
			basis = models.PriceBasisTaxInclusiveTotal
			confidence = models.PriceConfidenceVerified
		}
	}
	return basis, confidence
}

func roomNightlyPrice(room hotels.RoomType) float64 {
	if room.NightlyPrice > 0 {
		return room.NightlyPrice
	}
	// Property-level lead-in prices are NOT nightly rates — e.g. a HousingAnywhere
	// mid-term rental's room.Price is monthly rent (issue #277). Presenting it as a
	// per-night figure fabricated a ~30x inflated nightly rate. Return 0 (no nightly
	// claim) for property-level rooms; the lead-in figure stays in TotalPrice.
	if roomMatchConfidence(room) == models.RoomInventoryMatchPropertyLevelOnly {
		return 0
	}
	if floatPricesEqual(room.Price, room.TotalPrice) {
		return 0 // the price is the stay's, so the night's is not known
	}
	return room.Price
}

func roomOccupancyEvidence(room hotels.RoomType, need models.AccommodationNeed) (int, []int) {
	adults := need.Adults
	children := append([]int(nil), need.ChildrenAges...)
	if room.MaxGuests <= 0 {
		return adults, children
	}
	total := adults + len(children)
	if total <= room.MaxGuests {
		return adults, children
	}
	if room.MaxGuests <= adults {
		return room.MaxGuests, nil
	}
	childSlots := room.MaxGuests - adults
	if childSlots < len(children) {
		children = children[:childSlots]
	}
	return adults, children
}

func offerIDForRoom(hotel models.HotelResult, roomKey string) string {
	id := strings.TrimSpace(hotel.HotelID)
	if id == "" {
		id = strings.TrimSpace(hotel.Name)
	}
	return strings.ToLower(strings.Join([]string{id, roomKey}, "|"))
}

func newHotelDetailError(scope, code string, err error) hotelDetailError {
	return hotelDetailError{
		Scope:   scope,
		Code:    code,
		Message: fmt.Sprintf("%s: %v", scope, err),
	}
}

func comparableRoomPrice(room hotels.RoomType) float64 {
	if room.TotalPrice > 0 {
		return room.TotalPrice
	}
	if room.NightlyPrice > 0 {
		return room.NightlyPrice
	}
	return room.Price
}
