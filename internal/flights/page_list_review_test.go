package flights

import (
	"context"
	"encoding/base64"
	"strings"
	"testing"
)

// Review round 1 (gpt-20261222T235839Z-98637, muse-20261222T235842Z-99603).

// The price's currency is the one inside the token's price message (field 3,
// its field 3), never a code found elsewhere in the token.
func TestListCurrencyIsTheTokenField(t *testing.T) {
	// EUR as a top-level field (4) and as the flight-code field (2): neither
	// is the price's currency.
	elsewhere := base64.StdEncoding.EncodeToString([]byte("\x12\x03EUR\x22\x03EUR\x1a\x02\x08\x01"))
	rows, err := decodeListPage(p2Page(t, p2Row("AMS>BCN@2027,2,10", "133", elsewhere)), p2From, p2To, "2027-02-10", SearchOptions{ReturnDate: "2027-02-17", Adults: 1, Currency: "EUR"})
	if err != nil {
		t.Fatal(err)
	}
	if f := rows[[2]string{"AMS", "BCN"}][0]; f.Price != 0 || !strings.Contains(strings.Join(f.Warnings, ";"), listUnconfirmedCurrency) {
		t.Fatalf("EUR outside field 2 confirmed the price: %+v", f)
	}
	if got := tokenCurrency([]any{nil, []any{nil, eurToken}}); got != "EUR" {
		t.Fatalf("field-2 currency %q, want EUR", got)
	}
}

// A connection leg whose date is not a real day fails the page.
func TestListLegNeedsARealDate(t *testing.T) {
	row := p2Row("AMS>CDG@2027,2,10;CDG>BCN@2027,2,30", "133", eurToken)
	if _, err := decodeListPage(p2Page(t, row), p2From, p2To, "2027-02-10", p2Opts); err == nil {
		t.Fatal("a leg dated 30 February was accepted")
	}
}

// A code left off one side stays on the page on the other: a sixth origin
// that is also a destination keeps its destination pairs.
func TestListSidesSkipSeparately(t *testing.T) {
	from, to := map[string]string{}, map[string]string{}
	onListPage([]string{"AMS", "RTM", "EIN", "BRU", "DUS", "BCN"}, from)
	onListPage([]string{"BCN", "GRO"}, to)
	p := &listPage{date: "2027-02-10", skippedFrom: from, skippedTo: to}
	ctx := context.WithValue(t.Context(), listPageKey{}, p)
	if _, _, err := listPageFor(ctx, "AMS", "BCN", "2027-02-10", ""); err != errNoListRow {
		t.Errorf("AMS-BCN: %v, want the no-row note (BCN is on the page as a destination)", err)
	}
	if _, _, err := listPageFor(ctx, "BCN", "GRO", "2027-02-10", ""); !isListSkip(err) || !strings.Contains(err.Error(), "5 airports") {
		t.Errorf("BCN-GRO: %v, want the sixth-origin note", err)
	}
}
