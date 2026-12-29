package hotels

import (
	"strconv"
	"strings"

	"github.com/MikkoParkkola/trvl/internal/models"
)

func appendRoomInventoryOption(options []models.RoomInventoryQuote, quote models.RoomInventoryQuote) []models.RoomInventoryQuote {
	if quote.Provider == "" && quote.ProviderRoomName == "" && quote.NightlyPrice == 0 && quote.TotalPrice == 0 {
		return options
	}
	at, ok := sameRateIndex(options, quote)
	if !ok {
		return append(options, quote)
	}
	kept, changed := combineSameRate(options[at], quote)
	if !changed {
		return options
	}
	// options may be shared with a caller's room: change a copy.
	out := append([]models.RoomInventoryQuote(nil), options...)
	out[at] = kept
	return out
}

// sameRateIndex finds the one listed option that is the same rate as quote.
// Among options with the same display fields and compatible terms, an exact
// rate-ID match wins outright. A quote that fits several options and
// cannot say which stays separate rather than pinned to the wrong one (#890
// review), so that case, like no match, reports false.
func sameRateIndex(options []models.RoomInventoryQuote, quote models.RoomInventoryQuote) (int, bool) {
	want := quoteDisplayKey(quote)
	found, count := -1, 0
	byID, sameID := -1, 0 // one ID can hold two rates with opposite terms
	for i, o := range options {
		if quoteDisplayKey(o) != want || !sameRateTerms(o, quote) {
			continue
		}
		if quote.RateID != "" && o.RateID == quote.RateID {
			byID = i
			sameID++
		}
		found = i
		count++
	}
	if sameID > 0 {
		return byID, sameID == 1
	}
	return found, count == 1
}

// combineSameRate merges two sightings of one rate. The verified sighting is
// kept, so a duplicate never erases a verified rate. The rate ID and the meal
// are filled from the other one, and refund, cancellation and tax terms only
// when both share a rate ID. changed is false when the result equals prior.
func combineSameRate(prior, quote models.RoomInventoryQuote) (models.RoomInventoryQuote, bool) {
	kept, donor := prior, quote
	if quote.PriceConfidence == models.PriceConfidenceVerified && prior.PriceConfidence != models.PriceConfidenceVerified {
		kept, donor = quote, prior
	}
	sameID := kept.RateID != "" && kept.RateID == donor.RateID
	if kept.RateID == "" {
		kept.RateID = donor.RateID
	}
	if strings.TrimSpace(kept.Board) == "" {
		kept.Board = donor.Board
	}
	if kept.BreakfastIncluded == nil {
		kept.BreakfastIncluded = donor.BreakfastIncluded
	}
	// Without a shared rate ID these stay unknown: a guessed cancellation or tax
	// rule could be one no seller stated for this rate.
	if sameID && kept.Refundable == nil {
		kept.Refundable = donor.Refundable
	}
	if sameID && kept.FreeCancellation == nil {
		kept.FreeCancellation = donor.FreeCancellation
	}
	if sameID && kept.TaxesFeesIncluded == nil {
		kept.TaxesFeesIncluded = donor.TaxesFeesIncluded
	}
	same := kept.RateID == prior.RateID && kept.Board == prior.Board &&
		kept.Refundable == prior.Refundable && kept.FreeCancellation == prior.FreeCancellation &&
		kept.TaxesFeesIncluded == prior.TaxesFeesIncluded &&
		kept.BreakfastIncluded == prior.BreakfastIncluded && kept.PriceConfidence == prior.PriceConfidence
	return kept, !same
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
// (text, case ignored), breakfast, refund, free cancellation or taxes. A side that leaves a
// term out cannot tell the rates apart on it (#890).
func sameRateTerms(a, b models.RoomInventoryQuote) bool {
	if a.RateID != "" && b.RateID != "" && a.RateID != b.RateID {
		return false
	}
	ab, bb := strings.TrimSpace(a.Board), strings.TrimSpace(b.Board)
	if ab != "" && bb != "" && !strings.EqualFold(ab, bb) {
		return false
	}
	agree := func(x, y *bool) bool { return x == nil || y == nil || *x == *y }
	return agree(a.BreakfastIncluded, b.BreakfastIncluded) && agree(a.Refundable, b.Refundable) &&
		agree(a.FreeCancellation, b.FreeCancellation) && agree(a.TaxesFeesIncluded, b.TaxesFeesIncluded)
}
