package mcp

import (
	"cmp"
	"encoding/json"
	"math"
	"slices"
	"strings"

	"github.com/MikkoParkkola/trvl/internal/models"
)

// judgedRate is one rate of a room, made into an offer and held against the
// traveller's wishes, so the rate that leads is chosen knowing them.
type judgedRate struct {
	offer   models.AccommodationOffer
	quote   models.RoomInventoryQuote // as the seller states it, not converted
	roomKey string
	rank    [5]float64 // lower leads
	tie     string
}

// judgeRate ranks a rate by room match, fit, confirmed price and price of the
// stay in one currency, in that order. A night price counts for every night of
// the stay; when nights is 0, not known, it goes after the stay totals. Every
// step is a fixed number for the rate alone: comparing totals with nights pair
// by pair could run in a circle.
func judgeRate(offer models.AccommodationOffer, quote models.RoomInventoryQuote, roomKey, currency string, nights float64) judgedRate {
	r := judgedRate{offer: offer, quote: quote, roomKey: roomKey}
	switch quote.MatchConfidence {
	case models.RoomInventoryMatchExact:
	case models.RoomInventoryMatchSimilar:
		r.rank[0] = 1
	case models.RoomInventoryMatchPropertyLevelOnly:
		r.rank[0] = 3
	default:
		r.rank[0] = 2
	}
	switch {
	case offer.CriteriaMatched:
	case len(offer.MissingCriteria) == 0:
		r.rank[1] = 1
	default:
		r.rank[1] = 2
	}
	if offer.PriceConfidence != models.PriceConfidenceVerified {
		r.rank[2] = 1
	}
	r.rank[4] = roomInventoryQuotePrice(quote)
	if quote.TotalPrice <= 0 {
		if nights > 0 {
			r.rank[4] *= nights // for the order only, never shown
		} else {
			r.rank[3] = 1
		}
	}
	if !strings.EqualFold(quote.Currency, currency) {
		if rate, ok := convertRateFunc(quote.Currency, currency); ok {
			r.rank[4] *= rate
		} else {
			r.rank[4] = math.Inf(1) // cannot be compared, so never wins on price
		}
	}
	text, _ := json.Marshal(quote) // plain fields: cannot fail
	r.tie = roomKey + string(text)
	return r
}

func compareJudged(a, b judgedRate) int {
	if c := slices.Compare(a.rank[:], b.rank[:]); c != 0 {
		return c
	}
	return strings.Compare(a.tie, b.tie)
}

// compareSightings settles which of two sightings of one rate stays, the same
// way in any order: room match, price trust, the later check, then the text.
func compareSightings(a, b models.RoomInventoryQuote) int {
	match := func(q models.RoomInventoryQuote) int { return roomInventoryPriceRank("", "", q.MatchConfidence) }
	trust := func(q models.RoomInventoryQuote) int {
		return roomInventoryPriceRank(q.PriceBasis, q.PriceConfidence, q.MatchConfidence)
	}
	text := func(q models.RoomInventoryQuote) string {
		raw, _ := json.Marshal(q) // plain fields: cannot fail
		return string(raw)
	}
	return cmp.Or(cmp.Compare(match(a), match(b)), cmp.Compare(trust(a), trust(b)),
		a.CheckedAt.Compare(b.CheckedAt), strings.Compare(text(a), text(b)))
}

// comparisonCurrency is the one currency a hotel's rates are compared in: the
// asked one, else the hotel's, else the first by name among its rates.
func comparisonCurrency(asked, hotel string, groups []roomInventoryGroup) string {
	if own := firstNonEmpty(asked, hotel); own != "" {
		return own
	}
	first := ""
	for _, group := range groups {
		for _, quote := range group.quotes {
			if first == "" || quote.Currency < first {
				first = quote.Currency
			}
		}
	}
	return first
}

// nightsOf is the length of the stay: from the asked dates, else from rates that
// state both a night and a total and all say the same; 0 when neither tells.
func nightsOf(need models.AccommodationNeed, groups []roomInventoryGroup) float64 {
	if n := knownStayNights(need.CheckIn, need.CheckOut); n > 0 {
		return float64(n)
	}
	nights := 0.0
	for _, group := range groups {
		for _, quote := range group.quotes {
			if quote.NightlyPrice <= 0 || quote.TotalPrice <= 0 {
				continue
			}
			ratio := quote.TotalPrice / quote.NightlyPrice
			n := math.Round(ratio)
			if n < 1 || math.Abs(ratio-n) > 0.05 || (nights > 0 && n != nights) {
				return 0
			}
			nights = n
		}
	}
	return nights
}

func offersOf(rates []judgedRate) []models.AccommodationOffer {
	if len(rates) == 0 {
		return nil
	}
	offers := make([]models.AccommodationOffer, len(rates))
	for i, r := range rates {
		offers[i] = r.offer
	}
	return offers
}

// priceRooms fills the offers and the verified rate from the hotel's rooms,
// both from the same judged rates.
func (h *hotelWithDetails) priceRooms(need models.AccommodationNeed) {
	rates := leadingRates(h.HotelResult, h.RoomTypes, need, h.checkedAt)
	h.AccommodationOffers = offersOf(rates)
	h.VerifiedRate = verifiedRateOf(rates)
}

// verifiedRateOf is the best of the rooms' leading rates. It keeps the seller's
// own currency, since it has no field to say an amount was converted.
func verifiedRateOf(rates []judgedRate) *hotelVerifiedRate {
	if len(rates) == 0 {
		return nil
	}
	best := slices.MinFunc(rates, compareJudged)
	offer, quote := best.offer, best.quote
	return &hotelVerifiedRate{
		Provider:           offer.Provider,
		RoomName:           offer.RoomName,
		Price:              roomInventoryQuotePrice(quote),
		NightlyPrice:       quote.NightlyPrice,
		TotalPrice:         quote.TotalPrice,
		TaxesAndFees:       quote.TaxesAndFees,
		TaxesFeesIncluded:  quote.TaxesFeesIncluded,
		Currency:           quote.Currency,
		BookingURL:         offer.ProviderURL, // never the hotel's link, which can be another seller's
		BookingURLKind:     offer.BookingURLKind,
		PriceBasis:         offer.PriceBasis,
		PriceConfidence:    offer.PriceConfidence,
		RetrievedAt:        quote.CheckedAt,
		Freshness:          offer.Freshness,
		CancellationPolicy: quote.CancellationPolicy,
		Board:              quote.Board,
		BreakfastIncluded:  quote.BreakfastIncluded,
		Refundable:         quote.Refundable,
		FreeCancellation:   quote.FreeCancellation,
		roomKey:            best.roomKey,
	}
}
