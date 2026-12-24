package hotels

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/MikkoParkkola/trvl/internal/batchexec"
	"github.com/MikkoParkkola/trvl/internal/models"
)

// ErrPriceNoData means Google's price call answered without a payload and no
// fallback (SerpAPI, search page) produced a price either. It is a failure the
// caller can name, not a successful empty result.
var ErrPriceNoData = errors.New("price service returned no data")

// priceFallback resolves a payload-less price answer (SerpAPI, then the search
// page); a variable so tests can count and stub it. Assigned in init because
// the fallback's search path refers back to this lookup.
var priceFallback func(context.Context, HotelPriceOpts) (*models.HotelPriceResult, error)

func init() { priceFallback = tryPriceFallback }

// googleCallErr wraps a failed Google Hotels call. A call refused because an
// earlier quota refusal is still cooling down (batchexec.ErrRefused) is a rate
// limit, so it wraps models.ErrRateLimited; wrapped bare, an MCP gateway
// labels it a bad parameter.
func googleCallErr(op string, err error) error {
	if errors.Is(err, batchexec.ErrRefused) {
		return fmt.Errorf("%s: %w: %w", op, models.ErrRateLimited, err)
	}
	return fmt.Errorf("%s: %w", op, err)
}

// isNoProviderPricesError reports whether err is the routine "Google's
// payload contained no booking partner prices" outcome we want to surface
// gracefully. We match on the substring rather than a typed error so the
// behaviour stays robust if the parser layer is refactored.
func isNoProviderPricesError(err error) bool {
	if err == nil {
		return false
	}
	return strings.Contains(err.Error(), "no provider prices found")
}

// HotelPriceOpts configures a hotel price lookup with optional fallback search
// for hotels where Google's batchexecute RPC has no booking partner data.
type HotelPriceOpts struct {
	HotelID      string // Google place ID
	CheckIn      string // YYYY-MM-DD
	CheckOut     string // YYYY-MM-DD
	Currency     string // e.g. "EUR", "USD"
	Guests       int    // the whole party, children included; 0 means 2 adults
	ChildrenAges []int  // one age per child; the adults are Guests minus these (see models.PartyOf)
	Rooms        int    // rooms asked for; Google's partner prices are for one room (named in the reply)
	Location     string // optional city/hotel name hint for search-page fallback
}

// GetHotelPrices looks up booking provider prices for a specific hotel.
//
// The hotelID should be a Google place ID (e.g. "/g/11b6d4_v_4" or
// "ChIJ..."). These IDs are returned in hotel search results.
//
// When the internal batchexecute RPC returns no booking partner prices, the
// function first tries the optional SerpAPI selected-property detail path. If no
// key is configured and a Location hint is provided, it can fall back to the
// Google Hotels search page, but only when it can match the requested property.
// When every path comes back empty it fails with ErrPriceNoData. Google quota
// refusals (HTTP 429, wrb.fr status 13, an active cooldown) wrap
// models.ErrRateLimited.
//
// Dates should be in YYYY-MM-DD format.
func GetHotelPrices(ctx context.Context, hotelID string, checkIn, checkOut string, currency string) (*models.HotelPriceResult, error) {
	return GetHotelPricesWithOpts(ctx, HotelPriceOpts{
		HotelID:  hotelID,
		CheckIn:  checkIn,
		CheckOut: checkOut,
		Currency: currency,
	})
}

// GetHotelPricesWithOpts is like GetHotelPrices but accepts a full
// HotelPriceOpts struct including an optional Location for fallback.
func GetHotelPricesWithOpts(ctx context.Context, opts HotelPriceOpts) (*models.HotelPriceResult, error) {
	res, err := getHotelPricesWithOpts(ctx, opts)
	if res != nil {
		party := models.NewParty(opts.Guests, opts.ChildrenAges, opts.Rooms)
		res.Party = &party
		if opts.Rooms > 1 && len(res.Providers) > 0 {
			// Google's partner prices carry no room count.
			res.Notice = appendNotice(res.Notice, fmt.Sprintf("Prices are for one room; %d rooms were asked for.", opts.Rooms))
		}
	}
	return res, err
}

func getHotelPricesWithOpts(ctx context.Context, opts HotelPriceOpts) (*models.HotelPriceResult, error) {
	if opts.Currency == "" {
		opts.Currency = "USD"
	}
	res, err := hotelPricesRPC(ctx, opts)
	// "no provider prices found" is the routine payload-less answer (wrb.fr
	// status 3). Try the fallback chain; if it also comes back empty, say so
	// as a failure rather than an empty success.
	if isNoProviderPricesError(err) {
		fallback, refusal := priceFallback(ctx, opts)
		if fallback != nil {
			applyLinkDurability(fallback, opts.Guests, opts.ChildrenAges)
			return fallback, nil
		}
		if refusal != nil {
			return nil, fmt.Errorf("hotel %s: %w", opts.HotelID, refusal)
		}
		return nil, fmt.Errorf("hotel %s: %w", opts.HotelID, ErrPriceNoData)
	}
	return res, err
}

// hotelPricesRPC is Google's partner-price RPC alone, without the fallback
// chain. The rooms lookup calls it directly: its own search fallback reads
// Google's provider status, where a refusal behind another provider's price
// would otherwise be lost (#813).
func hotelPricesRPC(ctx context.Context, opts HotelPriceOpts) (*models.HotelPriceResult, error) {
	if opts.HotelID == "" {
		return nil, fmt.Errorf("hotel ID is required")
	}
	if opts.CheckIn == "" || opts.CheckOut == "" {
		return nil, fmt.Errorf("check-in and check-out dates are required")
	}
	if opts.Currency == "" {
		opts.Currency = "USD"
	}

	checkInArr, err := parseDateArray(opts.CheckIn)
	if err != nil {
		return nil, fmt.Errorf("parse check-in date: %w", err)
	}
	checkOutArr, err := parseDateArray(opts.CheckOut)
	if err != nil {
		return nil, fmt.Errorf("parse check-out date: %w", err)
	}

	client := DefaultClient()
	adults, _ := models.PartyOf(opts.Guests, opts.ChildrenAges)
	encoded := batchexec.BuildHotelPricePayloadWithOccupancy(opts.HotelID, checkInArr, checkOutArr, opts.Currency, adults, opts.ChildrenAges)

	status, body, err := client.BatchExecute(ctx, encoded)
	if err != nil {
		return nil, googleCallErr("hotel price request", err)
	}

	if status == 403 {
		return nil, batchexec.ErrBlocked
	}
	if batchexec.QuotaRefusal(status, body) {
		return nil, googleCooldownErr(ctx, client, "google hotel prices", status)
	}
	if status != 200 {
		return nil, fmt.Errorf("hotel price lookup returned status %d", status)
	}
	if len(body) < 50 {
		return nil, fmt.Errorf("hotel price lookup returned empty response")
	}

	entries, err := batchexec.DecodeBatchResponse(body)
	if err != nil {
		return nil, fmt.Errorf("decode hotel price response: %w", err)
	}

	providers, err := ParseHotelPriceResponse(entries)
	if err != nil {
		return nil, fmt.Errorf("parse hotel prices: %w", err)
	}

	// Set currency on providers that don't have one.
	for i := range providers {
		if providers[i].Currency == "" {
			providers[i].Currency = opts.Currency
		}
	}

	result := &models.HotelPriceResult{
		Success:   true,
		HotelID:   opts.HotelID,
		CheckIn:   opts.CheckIn,
		CheckOut:  opts.CheckOut,
		Providers: providers,
	}
	applyLinkDurability(result, opts.Guests, opts.ChildrenAges)
	return result, nil
}

// tryPriceFallback resolves no-provider responses. Prefer the optional SerpAPI
// selected-property detail path because it can expose the same OTA matrix users
// see after selecting a Google Hotels property. The search-page fallback is last
// and only returns a property lead-in when it can match the requested hotel.
// With no price, it returns the strongest Google refusal its searches met, so
// a refused fallback is not reported as "no data" (#834).
func tryPriceFallback(ctx context.Context, opts HotelPriceOpts) (*models.HotelPriceResult, error) {
	if fallback := trySerpAPIPriceFallback(ctx, opts); fallback != nil {
		return fallback, nil
	}

	var google googleOutcome
	if opts.Location != "" {
		searchOpts := HotelSearchOptions{
			CheckIn:      opts.CheckIn,
			CheckOut:     opts.CheckOut,
			Guests:       opts.Guests,
			ChildrenAges: opts.ChildrenAges,
			Currency:     opts.Currency,
			MaxPages:     1,
		}

		client := DefaultClient()
		candidates := buildLocationCandidates(opts.Location)
		var result *models.HotelSearchResult
		for _, loc := range candidates {
			r, call, err := searchHotelsCall(ctx, client, loc, searchOpts)
			if err == nil && len(r.Hotels) > 0 {
				result = r
				hotel := searchPageFallbackHotel(result, opts)
				google.merge(call, hotel != nil && hotel.Price > 0)
				break
			}
			google.merge(call, false)
		}
		if result != nil && len(result.Hotels) > 0 {
			hotel := searchPageFallbackHotel(result, opts)
			if hotel != nil && hotel.Price > 0 {
				cur := opts.Currency
				if cur == "" {
					cur = hotel.Currency
				}
				return &models.HotelPriceResult{
					Success:  true,
					HotelID:  opts.HotelID,
					CheckIn:  opts.CheckIn,
					CheckOut: opts.CheckOut,
					Providers: []models.ProviderPrice{
						{
							Provider:        "Google Hotels",
							Price:           hotel.Price,
							NightlyPrice:    hotel.Price,
							Currency:        cur,
							ProviderURL:     hotel.BookingURL,
							PriceBasis:      models.PriceBasisLeadIn,
							PriceConfidence: models.PriceConfidenceUnverified,
						},
					},
					Notice: "search-page lead-in fallback only; selected-property OTA matrix unavailable",
				}, nil
			}
		}

	}

	return nil, google.Err()
}

func searchPageFallbackHotel(result *models.HotelSearchResult, opts HotelPriceOpts) *models.HotelResult {
	if result == nil {
		return nil
	}
	for i := range result.Hotels {
		if result.Hotels[i].HotelID == opts.HotelID {
			return &result.Hotels[i]
		}
	}
	if locationHintLooksLikePropertyName(opts.Location) {
		return findBestNameMatch(result.Hotels, opts.Location)
	}
	return nil
}

func locationHintLooksLikePropertyName(location string) bool {
	location = strings.TrimSpace(location)
	if location == "" {
		return false
	}
	if strings.Contains(location, ",") {
		return true
	}
	words := strings.Fields(strings.ToLower(location))
	if len(words) >= 3 {
		return true
	}
	for _, word := range words {
		switch word {
		case "hotel", "hotels", "resort", "resorts", "villa", "villas", "suite", "suites",
			"apartment", "apartments", "hostel", "hostels", "inn", "motel", "bnb",
			"guesthouse", "guest", "palace", "thermae", "spa":
			return true
		}
	}
	return false
}
