package hotels

import (
	"context"
	"slices"
	"sort"
	"strconv"
	"strings"
	"unicode"

	"github.com/MikkoParkkola/trvl/internal/models"
	"github.com/MikkoParkkola/trvl/internal/serpapi"
)

const serpapiFallbackNotice = "verified via SerpAPI Google Hotels property details after Google returned no booking partner prices"

var (
	serpapiAPIKeyFunc                 = serpapi.APIKey
	serpapiResolveGoogleMapsPlaceFunc = serpapi.ResolveGoogleMapsPlace
	serpapiSearchHotelsFunc           = serpapi.SearchHotelsWithOptions
	serpapiGetPropertyDetailsFunc     = serpapi.GetPropertyDetails
)

func trySerpAPIPriceFallback(ctx context.Context, opts HotelPriceOpts) *models.HotelPriceResult {
	if strings.TrimSpace(serpapiAPIKeyFunc()) == "" {
		return nil
	}

	query, place := serpapiFallbackQuery(ctx, opts.HotelID, opts.Location)
	if query == "" {
		return nil
	}

	adults, _ := models.PartyOf(opts.Guests, opts.ChildrenAges)
	searchOpts := serpapiFallbackSearchOptions(
		query,
		opts.CheckIn,
		opts.CheckOut,
		opts.Currency,
		adults,
		opts.ChildrenAges,
	)
	result, err := serpapiSearchHotelsFunc(ctx, searchOpts)
	if err != nil || result == nil {
		return nil
	}

	hotel := findSerpAPIHotel(result, place, opts.Location, opts.HotelID)
	if hotel == nil {
		return nil
	}
	hotel = selectedSerpAPIPropertyDetails(ctx, hotel, searchOpts)
	providers := providerPricesFromSerpAPIHotel(hotel, opts.Currency, agodaNights(opts.CheckIn, opts.CheckOut))
	if len(providers) == 0 {
		return nil
	}

	name := hotel.Name
	if name == "" && place != nil {
		name = place.Title
	}
	return &models.HotelPriceResult{
		Success:   true,
		HotelID:   opts.HotelID,
		Name:      name,
		CheckIn:   opts.CheckIn,
		CheckOut:  opts.CheckOut,
		Providers: providers,
		Notice:    serpapiFallbackNotice,
	}
}

func trySerpAPIRoomFallback(ctx context.Context, opts RoomSearchOptions) ([]RoomType, string, string) {
	if strings.TrimSpace(serpapiAPIKeyFunc()) == "" {
		return nil, "", ""
	}

	query, place := serpapiFallbackQuery(ctx, opts.HotelID, opts.Location)
	if query == "" {
		return nil, "", ""
	}

	adults, _ := models.PartyOf(opts.Guests, opts.ChildrenAges)
	searchOpts := serpapiFallbackSearchOptions(
		query,
		opts.CheckIn,
		opts.CheckOut,
		opts.Currency,
		adults,
		opts.ChildrenAges,
	)
	// google_hotels returns ~20 properties per page. A specific requested
	// property may rank below page 1, so page forward (capped) until the name
	// matches. findSerpAPIHotel returns the first priced hotel for pure-locality
	// searches, so this loop only spends extra quota when a specific property
	// was requested and missed.
	const serpapiFallbackMaxPages = 3
	var hotel *serpapi.Hotel
	scanned := 0
	var lastErr error
	for page := 0; page < serpapiFallbackMaxPages; page++ {
		result, err := serpapiSearchHotelsFunc(ctx, searchOpts)
		if err != nil || result == nil {
			lastErr = err
			break
		}
		scanned += len(result.Properties)
		if hotel = findSerpAPIHotel(result, place, opts.Location, opts.HotelID); hotel != nil {
			break
		}
		token := strings.TrimSpace(result.SerpapiPagination.NextPageToken)
		if token == "" {
			break
		}
		searchOpts.NextPageToken = token
	}
	if hotel == nil {
		// A retryable bot-wall / 429 on the metered search is not a genuine
		// "no match"; surface it so a withheld Google Hotels price is not read
		// as absent inventory. Hard failures and plain misses stay silent.
		return nil, "", providerRateLimitNotice("SerpAPI", lastErr)
	}
	searchOpts.NextPageToken = "" // detail fetch is by property token; drop stale page cursor
	hotel = selectedSerpAPIPropertyDetails(ctx, hotel, searchOpts)
	rooms := roomTypesFromSerpAPIHotel(hotel, opts.Currency, agodaNights(opts.CheckIn, opts.CheckOut))
	if len(rooms) == 0 {
		return nil, "", ""
	}

	name := hotel.Name
	if name == "" && place != nil {
		name = place.Title
	}
	return rooms, name, serpapiFallbackNotice
}

func serpapiFallbackQuery(ctx context.Context, hotelID, location string) (string, *serpapi.MapsPlace) {
	location = strings.TrimSpace(location)
	place, err := serpapiResolveGoogleMapsPlaceFunc(ctx, hotelID)
	if err == nil && place != nil {
		if query := mapsPlaceQuery(place, location); query != "" {
			return query, place
		}
	}
	return location, nil
}

func mapsPlaceQuery(place *serpapi.MapsPlace, fallback string) string {
	fallback = strings.TrimSpace(fallback)
	// google_hotels is a destination engine: a hotel-name query returns zero
	// properties. The caller's location hint may carry the hotel name (it
	// doubles as a search-page hint upstream), so derive a clean locality from
	// the resolved place address first; findSerpAPIHotel then name-matches the
	// specific property out of the city results.
	if place != nil {
		if locality := mapsPlaceLocality(place.Address); locality != "" {
			return locality
		}
	}
	if fallback != "" {
		return fallback
	}
	if place != nil {
		return strings.TrimSpace(place.Title)
	}
	return ""
}

func mapsPlaceLocality(address string) string {
	parts := strings.Split(address, ",")
	for i := len(parts) - 2; i >= 0; i-- {
		if locality := cleanAddressLocality(parts[i]); locality != "" {
			return locality
		}
	}
	for i := len(parts) - 1; i >= 0; i-- {
		if locality := cleanAddressLocality(parts[i]); locality != "" {
			return locality
		}
	}
	return ""
}

func cleanAddressLocality(part string) string {
	fields := strings.Fields(strings.TrimSpace(part))
	if len(fields) == 0 {
		return ""
	}
	keep := make([]string, 0, len(fields))
	for _, field := range fields {
		field = strings.Trim(field, " .;:-")
		if field == "" || containsDigit(field) || shortAllUpper(field) {
			continue
		}
		keep = append(keep, field)
	}
	return strings.Join(keep, " ")
}

func containsDigit(value string) bool {
	for _, r := range value {
		if unicode.IsDigit(r) {
			return true
		}
	}
	return false
}

func shortAllUpper(value string) bool {
	runes := []rune(value)
	if len(runes) == 0 || len(runes) > 3 {
		return false
	}
	hasLetter := false
	for _, r := range runes {
		if !unicode.IsLetter(r) {
			return false
		}
		hasLetter = true
		if unicode.ToUpper(r) != r {
			return false
		}
	}
	return hasLetter
}

func serpapiFallbackSearchOptions(query, checkIn, checkOut, currency string, adults int, childrenAges []int) serpapi.SearchOptions {
	if adults <= 0 {
		adults = 2
	}
	if currency == "" {
		currency = "USD"
	}
	return serpapi.SearchOptions{
		Query:        query,
		CheckIn:      checkIn,
		CheckOut:     checkOut,
		Currency:     currency,
		Adults:       adults,
		ChildrenAges: append([]int(nil), childrenAges...),
		GL:           "us",
		HL:           "en",
	}
}

func selectedSerpAPIPropertyDetails(ctx context.Context, hotel *serpapi.Hotel, opts serpapi.SearchOptions) *serpapi.Hotel {
	if hotel == nil || len(hotel.ProviderOptions()) > 0 || strings.TrimSpace(hotel.PropertyToken) == "" {
		return hotel
	}
	detail, err := serpapiGetPropertyDetailsFunc(ctx, opts, hotel.PropertyToken)
	if err != nil || detail == nil {
		return hotel
	}
	if detail.Name == "" {
		detail.Name = hotel.Name
	}
	if detail.PropertyToken == "" {
		detail.PropertyToken = hotel.PropertyToken
	}
	if detail.Link == "" {
		detail.Link = hotel.Link
	}
	if detail.RatePerNight.Extracted <= 0 {
		detail.RatePerNight = hotel.RatePerNight
	}
	if detail.TotalRate.Extracted <= 0 {
		detail.TotalRate = hotel.TotalRate
	}
	if detail.PriceVerification == nil {
		detail.PriceVerification = hotel.PriceVerification
	}
	return detail
}

func findSerpAPIHotel(result *serpapi.Response, place *serpapi.MapsPlace, nameHints ...string) *serpapi.Hotel {
	if result == nil {
		return nil
	}
	hotels := make([]serpapi.Hotel, 0, len(result.Properties)+len(result.Ads))
	hotels = append(hotels, result.Properties...)
	hotels = append(hotels, result.Ads...)
	if len(hotels) == 0 {
		return nil
	}

	if place != nil && place.Title != "" {
		for i := range hotels {
			if sameSerpAPIHotelName(hotels[i].Name, place.Title) {
				return &hotels[i]
			}
		}
		return nil
	}

	// No resolved Google Maps place: only return a result that name-matches the
	// requested property. When the caller asked for a specific hotel that does
	// not match any result, we must NOT fall through to an arbitrary priced
	// hotel — that would label a *different* property's prices as verified.
	// (Reported by RobertoReale: querying "Hotel Villa Maria" with SerpAPI
	// active returned "Miramare Sea Resort & Spa" at verified confidence.) The
	// safe outcome is no match, which surfaces upstream as providers: null.
	requestedProperty := false
	for _, hint := range nameHints {
		hint = strings.TrimSpace(hint)
		if hint == "" || !locationHintLooksLikePropertyName(hint) {
			continue
		}
		requestedProperty = true
		for i := range hotels {
			if sameSerpAPIHotelName(hotels[i].Name, hint) {
				return &hotels[i]
			}
		}
	}
	if requestedProperty {
		return nil
	}

	// No specific-property intent (pure locality/area search): a single priced
	// lead is acceptable.
	for i := range hotels {
		if len(hotels[i].ProviderOptions()) > 0 || hotels[i].TotalPrice() > 0 {
			return &hotels[i]
		}
	}
	return nil
}

func providerPricesFromSerpAPIHotel(hotel *serpapi.Hotel, currency string, nights int) []models.ProviderPrice {
	if hotel == nil {
		return nil
	}
	currency = serpapiCurrency(hotel, currency)
	var providers []models.ProviderPrice
	for _, option := range hotel.ProviderOptions() {
		price := option.TotalRate.Extracted
		basis, confidence := models.PriceBasisTaxInclusiveTotal, models.PriceConfidenceVerified
		if price <= 0 {
			// Every price in this list is for the stay, so a seller that states
			// only a night is not ranked as the cheapest one.
			price = option.RatePerNight.Extracted * float64(nights)
			basis, confidence = models.PriceBasisRoomTotal, models.PriceConfidenceRoomLevel
		}
		if price <= 0 {
			continue
		}
		// #171: when the shown total equals the pre-tax figure, taxes/fees are
		// added at checkout and this price will grow. Only flag when both
		// numbers are present.
		taxAtCheckout := option.TotalRate.Extracted > 0 &&
			option.TotalRate.BeforeFeesExtracted > 0 &&
			pricesEqual(option.TotalRate.Extracted, option.TotalRate.BeforeFeesExtracted)
		// Carry the seller's cancellation terms through instead of discarding
		// them (trvl#535). They were already being read here and dropped on the
		// way into the per-seller list, which is why hotel-price results could
		// never reach a "ready to book" verdict: refundability was declared
		// permanently unavailable on this path.
		//
		// Set only from an explicit true. The upstream flag is a positive badge
		// that is absent when there is no free-cancellation offer, so a false
		// means "the seller said nothing", not "not refundable" -- and rendering
		// that absence as a negative would be exactly the guess-presented-as-fact
		// this ticket's lineage exists to prevent.
		var freeCancel *bool
		if option.FreeCancellation {
			yes := true
			freeCancel = &yes
		}
		until := strings.TrimSpace(option.FreeCancellationUntilDate)
		if t := strings.TrimSpace(option.FreeCancellationUntilTime); until != "" && t != "" {
			until += " " + t
		}

		providers = append(providers, models.ProviderPrice{
			Provider:              serpapiProviderName(option.Source),
			Price:                 price,
			NightlyPrice:          option.RatePerNight.Extracted,
			TotalPrice:            price,
			Currency:              currency,
			ProviderURL:           option.Link,
			PriceBasis:            basis,
			PriceConfidence:       confidence,
			Official:              option.Official,
			TaxAddedAtCheckout:    taxAtCheckout,
			FreeCancellation:      freeCancel,
			FreeCancellationUntil: until,
		})
	}
	return dedupeAndSortProviderPrices(providers)
}

func roomTypesFromSerpAPIHotel(hotel *serpapi.Hotel, currency string, nights int) []RoomType {
	if hotel == nil {
		return nil
	}
	currency = serpapiCurrency(hotel, currency)
	var rooms []RoomType
	for _, offer := range hotel.ProviderOptions() {
		if len(offer.Rooms) == 0 {
			if room, ok := roomTypeFromSerpAPIOffer(offer, nil, currency, nights); ok {
				rooms = append(rooms, room)
			}
			continue
		}
		for i := range offer.Rooms {
			roomOption := offer.Rooms[i]
			if len(roomOption.Rates) == 0 {
				if room, ok := roomTypeFromSerpAPIOffer(offer, &roomOption, currency, nights); ok {
					rooms = append(rooms, room)
				}
				continue
			}
			for _, rate := range roomOption.Rates {
				if rate.Source == "" {
					rate.Source = offer.Source
				}
				if rate.FreeCancellationUntilDate == "" {
					rate.FreeCancellationUntilDate = offer.FreeCancellationUntilDate
				}
				if rate.FreeCancellationUntilTime == "" {
					rate.FreeCancellationUntilTime = offer.FreeCancellationUntilTime
				}
				if !rate.FreeCancellation {
					rate.FreeCancellation = offer.FreeCancellation
				}
				// The seller's benefits text is not copied to the rate: it
				// describes the seller's own lead offer, so "breakfast included"
				// there says nothing about this rate.
				// The room's total and nightly are single representatives
				// across all its rates. Blank each one for this call only when
				// the rate supplies its own, so a rate keeps its own figure
				// where it has one and still falls back to the room's where it
				// does not. Blanking the two independently keeps a nightly-only
				// rate's stay total (from the room) distinct from its nightly.
				// Name and occupancy still come from the room; the link is the
				// room's when it has one, otherwise the rate's own.
				ctx := roomOption
				if rate.TotalRate.Extracted > 0 {
					ctx.TotalRate = serpapi.Rate{}
				}
				if rate.RatePerNight.Extracted > 0 {
					ctx.RatePerNight = serpapi.Rate{}
				}
				if room, ok := roomTypeFromSerpAPIOffer(rate, &ctx, currency, nights); ok {
					rooms = append(rooms, room)
				}
			}
		}
	}
	if len(rooms) == 0 && hotel.TotalPrice() > 0 {
		rooms = append(rooms, RoomType{
			Name:            "Standard Room",
			Price:           hotel.TotalPrice(),
			TotalPrice:      hotel.TotalPrice(),
			Currency:        currency,
			Provider:        serpapiProviderName(serpapiVerifiedSource(hotel)),
			Source:          "serpapi",
			MatchConfidence: models.RoomInventoryMatchPropertyLevelOnly,
		})
	}
	return dedupeAndSortRoomTypes(rooms)
}

func dedupeAndSortProviderPrices(providers []models.ProviderPrice) []models.ProviderPrice {
	if len(providers) == 0 {
		return providers
	}
	seen := make(map[string]bool, len(providers))
	deduped := make([]models.ProviderPrice, 0, len(providers))
	for _, provider := range providers {
		key := provider.Provider + "|" + provider.Currency + "|" + formatPriceKey(provider.Price) + "|" + provider.PriceBasis
		if seen[key] {
			continue
		}
		seen[key] = true
		deduped = append(deduped, provider)
	}
	sort.SliceStable(deduped, func(i, j int) bool {
		if deduped[i].Price == deduped[j].Price {
			return deduped[i].Provider < deduped[j].Provider
		}
		return deduped[i].Price < deduped[j].Price
	})
	return deduped
}

func dedupeAndSortRoomTypes(rooms []RoomType) []RoomType {
	if len(rooms) == 0 {
		return rooms
	}
	seen := make(map[roomDedupKey]bool, len(rooms))
	deduped := make([]RoomType, 0, len(rooms))
	for _, room := range rooms {
		key := roomTypeDedupKey(room)
		if seen[key] {
			continue
		}
		seen[key] = true
		deduped = append(deduped, room)
	}
	sort.SliceStable(deduped, func(i, j int) bool {
		if deduped[i].Price == deduped[j].Price {
			if deduped[i].Name == deduped[j].Name {
				return deduped[i].Provider < deduped[j].Provider
			}
			return deduped[i].Name < deduped[j].Name
		}
		return deduped[i].Price < deduped[j].Price
	})
	return deduped
}

func formatPriceKey(price float64) string {
	return strings.TrimRight(strings.TrimRight(strconv.FormatFloat(price, 'f', 2, 64), "0"), ".")
}

// roomDedupKey names one bookable plan. When two keys are equal the same plan
// was listed twice. A comparable struct, not a joined string, keeps every field
// on its own axis so a supplier's free text can never bleed between fields.
type roomDedupKey struct {
	provider, name, currency          string
	price, nightly, taxes             float64
	cancellation, board, rateID, rate string
	maxGuests                         int
	refundable, freeCancel            string
	breakfast, taxIncluded            string
}

// roomTypeDedupKey fills that struct. Price alone does not separate plans; board,
// rate id, plan name, tax amount, guest count and the refund/breakfast/tax flags
// all do, so a breakfast plan and a room-only one at one price remain two cards
// with their own terms. Free text is lower-cased and whitespace-normalised; the
// opaque rate id is matched byte-for-byte. An absent flag records "the seller did
// not say" and never collapses onto a stated yes or no.
func roomTypeDedupKey(room RoomType) roomDedupKey {
	fold := func(s string) string { return strings.ToLower(strings.Join(strings.Fields(s), " ")) }
	flag := func(p *bool) string {
		if p == nil {
			return "unset"
		}
		if *p {
			return "yes"
		}
		return "no"
	}
	return roomDedupKey{
		provider: fold(room.Provider), name: fold(room.Name), currency: fold(room.Currency),
		price: room.Price, nightly: room.NightlyPrice, taxes: room.TaxesAndFees,
		cancellation: fold(room.CancellationPolicy), board: fold(room.Board),
		rateID: strings.TrimSpace(room.RateID), rate: fold(room.RatePlanName),
		maxGuests:  room.MaxGuests,
		refundable: flag(room.Refundable), freeCancel: flag(room.FreeCancellation),
		breakfast: flag(room.BreakfastIncluded), taxIncluded: flag(room.TaxesFeesIncluded),
	}
}

func roomTypeFromSerpAPIOffer(offer serpapi.PriceOption, room *serpapi.RoomOption, currency string, nights int) (RoomType, bool) {
	stay := offer.TotalRate
	nightly := offer.RatePerNight.Extracted
	name := "Standard Room"
	maxGuests := 0
	providerURL := offer.Link
	matchConfidence := models.RoomInventoryMatchPropertyLevelOnly
	if room != nil {
		if room.Name != "" {
			name = room.Name
		}
		if room.Link != "" {
			providerURL = room.Link
		}
		if room.TotalRate.Extracted > 0 {
			stay = room.TotalRate
		}
		if room.RatePerNight.Extracted > 0 {
			nightly = room.RatePerNight.Extracted
		}
		maxGuests = room.NumGuests
		matchConfidence = models.RoomInventoryMatchExact
	}
	total := stay.Extracted
	if total <= 0 {
		total = nightly * float64(nights)
	}
	if total <= 0 {
		return RoomType{}, false
	}

	result := RoomType{
		Name:            name,
		Price:           total,
		NightlyPrice:    nightly,
		TotalPrice:      total,
		Currency:        currency,
		Provider:        serpapiProviderName(offer.Source),
		ProviderURL:     providerURL,
		Source:          "serpapi",
		RatePlanName:    offer.Benefits,
		MatchConfidence: matchConfidence,
		MaxGuests:       maxGuests,
		nameInvented:    room == nil || room.Name == "",
	}
	if offer.FreeCancellation {
		result.FreeCancellation = boolPtr(true)
		result.Refundable = boolPtr(true)
		result.CancellationPolicy = freeCancellationPolicy(offer)
	}
	result.Board, result.BreakfastIncluded = serpapiBoard(offer)
	// A before-fees figure beside the total tells whether the shown total already
	// includes taxes and fees. Equal figures mean fees are added at checkout (not
	// yet included); a higher total means they are baked in, and the gap is the
	// fee amount. Both come from the record the shown total came from.
	if stay.Extracted > 0 && stay.BeforeFeesExtracted > 0 {
		switch {
		case pricesEqual(stay.Extracted, stay.BeforeFeesExtracted):
			result.TaxesFeesIncluded = boolPtr(false)
		case stay.Extracted > stay.BeforeFeesExtracted:
			result.TaxesFeesIncluded = boolPtr(true)
			result.TaxesAndFees = stay.Extracted - stay.BeforeFeesExtracted
		}
	}
	return result, true
}

// serpapiBoard returns the meals a rate includes: the rate's own breakfast flag
// first, then its list of inclusions, then plain words in its benefits text. A
// text that only mentions breakfast ("available for a fee") leaves both empty.
func serpapiBoard(offer serpapi.PriceOption) (string, *bool) {
	benefits := strings.Join(strings.Fields(offer.Benefits), " ")
	board, breakfast := extractBoardMetadata(benefits)
	isBreakfast := func(s string) bool { return strings.EqualFold(strings.TrimSpace(s), "breakfast") }
	stated := offer.BreakfastIncluded
	if stated == nil && (slices.ContainsFunc(offer.Inclusions, isBreakfast) || isBreakfast(benefits)) {
		stated = boolPtr(true)
	}
	switch {
	case stated == nil || breakfast != nil && *breakfast == *stated:
		return board, breakfast
	case *stated:
		return "breakfast_included", stated
	default: // no breakfast; other meals are not known
		return "", stated
	}
}

func freeCancellationPolicy(offer serpapi.PriceOption) string {
	if offer.FreeCancellationUntilDate == "" {
		return "Free cancellation"
	}
	policy := "Free cancellation until " + offer.FreeCancellationUntilDate
	if offer.FreeCancellationUntilTime != "" {
		policy += " " + offer.FreeCancellationUntilTime
	}
	return policy
}

func serpapiProviderName(source string) string {
	source = strings.TrimSpace(source)
	if source == "" {
		return "Google Hotels"
	}
	return source
}

func serpapiVerifiedSource(hotel *serpapi.Hotel) string {
	if hotel != nil && hotel.PriceVerification != nil && hotel.PriceVerification.Source != "" {
		return hotel.PriceVerification.Source
	}
	return "Google Hotels"
}

func serpapiCurrency(hotel *serpapi.Hotel, fallback string) string {
	if fallback != "" {
		return fallback
	}
	if hotel != nil && hotel.PriceVerification != nil && hotel.PriceVerification.Currency != "" {
		return hotel.PriceVerification.Currency
	}
	return "USD"
}

func boolPtr(value bool) *bool {
	return &value
}

func sameSerpAPIHotelName(a, b string) bool {
	na := normalizeSerpAPIHotelName(a)
	nb := normalizeSerpAPIHotelName(b)
	if na == "" || nb == "" {
		return false
	}
	if na == nb {
		return true
	}
	na = strings.TrimPrefix(na, "hotel ")
	nb = strings.TrimPrefix(nb, "hotel ")
	return na == nb || strings.Contains(na, nb) || strings.Contains(nb, na)
}

func normalizeSerpAPIHotelName(value string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(value) {
		switch {
		case unicode.IsLetter(r), unicode.IsDigit(r):
			b.WriteRune(r)
		case unicode.IsSpace(r), r == '-' || r == '_' || r == '\'' || r == 8217:
			b.WriteByte(' ')
		}
	}
	return strings.Join(strings.Fields(b.String()), " ")
}
