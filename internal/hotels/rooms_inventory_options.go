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
