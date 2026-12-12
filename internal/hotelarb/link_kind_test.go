package hotelarb

import (
	"testing"

	"github.com/MikkoParkkola/trvl/internal/models"
)

// MIK-11197: a re-book decision that carries the quote's link says what the
// link opens, and one without a link says nothing.
func TestRebookDecisionLabelsItsLink(t *testing.T) {
	hold := Hold{ID: "h1", HotelName: "Hotel X", OriginalPrice: 400, Currency: "EUR", Refundable: true}

	withLink := EvaluateRebook(hold, PriceQuote{Price: 300, Currency: "EUR", Provider: "Direct", BookingURL: "https://example.test/room"}, RebookOptions{MinSavings: 25})
	if withLink.BookingURL == "" || withLink.BookingURLKind != models.BookingURLUnknown {
		t.Errorf("link %q kind %q, want unknown", withLink.BookingURL, withLink.BookingURLKind)
	}

	bare := EvaluateRebook(hold, PriceQuote{Price: 300, Currency: "EUR"}, RebookOptions{MinSavings: 25})
	if bare.BookingURL != "" || bare.BookingURLKind != "" {
		t.Errorf("no link, yet kind %q", bare.BookingURLKind)
	}
}
