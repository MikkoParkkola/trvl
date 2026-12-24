package flights

import (
	"encoding/base64"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/MikkoParkkola/trvl/internal/batchexec"
	"github.com/MikkoParkkola/trvl/internal/models"
)

// listWholeTripWarning goes on every Google fare from a round-trip list page:
// each row is an outbound choice priced as the cheapest round trip for the
// whole list, and nothing in the row says which airport the flight home uses.
const listWholeTripWarning = "round-trip price for your whole list: the flight home may leave from or land at another airport of your list"

// listUnconfirmedCurrency goes on a list-page fare whose price is withheld.
const listUnconfirmedCurrency = "price not shown: its currency could not be confirmed"

// decodeListPage checks a served list page and returns its fares keyed by
// their own (first departure, last arrival) pair. Any failed check fails the
// whole page, so a page that answered something else shows no fare at all.
func decodeListPage(page batchexec.FlightsPage, origins, dests []string, date string, opts SearchOptions) (map[[2]string][]models.FlightResult, error) {
	if problem := flightsBlockProblem(page.Data); problem != "" {
		return nil, errors.New("google flights list page: data block of an unknown shape: " + problem + " (layout changed?)")
	}
	if err := listEchoMatches(page.Query, origins, dests, date, opts); err != nil {
		return nil, err
	}
	byPair := map[[2]string][]models.FlightResult{}
	raw, err := batchexec.ExtractFlightData(page.Data)
	if err != nil {
		return byPair, nil // a well-formed block with no rows: no flight for the whole list
	}
	if err := rowsAreWhole(raw); err != nil {
		return nil, err
	}
	fares := parseFlights(raw)
	if len(fares) != len(raw) {
		return nil, fmt.Errorf("google flights list page: %d of %d rows unreadable (layout changed?)", len(raw)-len(fares), len(raw))
	}
	if err := rowsDepartOn(fares, date); err != nil {
		return nil, err
	}
	for i, f := range fares {
		from := f.Legs[0].DepartureAirport.Code
		to := f.Legs[len(f.Legs)-1].ArrivalAirport.Code
		if !slices.Contains(origins, from) || !slices.Contains(dests, to) {
			return nil, fmt.Errorf("google flights list page has a %s-%s row, outside the airports asked (page not for this search)", from, to)
		}
		f.Provider = "google_flights"
		withholdUnconfirmedPrice(&f, tokenCurrency(raw[i]), opts.Currency)
		if opts.ReturnDate != "" {
			f.Warnings = append(f.Warnings, listWholeTripWarning)
		} else {
			f.BookingURL = buildFlightBookingURL(from, to, date, "", "")
		}
		key := [2]string{from, to}
		byPair[key] = append(byPair[key], f)
	}
	return byPair, nil
}

// rowsAreWhole refuses a row with no legs, or with an entry that is not a
// complete leg: departure code, arrival code, and real departure and arrival
// dates. The row parser skips an entry that is not a list and keeps a leg
// whose fields are missing (parse.go:139-160); a list page must not place a
// fare from such a row.
func rowsAreWhole(raw []any) error {
	for i, r := range raw {
		legs := listAt(listAt(asList(r), 0), 2)
		if len(legs) == 0 {
			return fmt.Errorf("google flights list page: row %d carries no legs (layout changed?)", i+1)
		}
		for _, l := range legs {
			leg := asList(l)
			if stringAt(leg, 3) == "" || stringAt(leg, 6) == "" || !isCalendarDate(listAt(leg, 20)) || !isCalendarDate(listAt(leg, 21)) {
				return fmt.Errorf("google flights list page: row %d carries an incomplete leg (layout changed?)", i+1)
			}
		}
	}
	return nil
}

// stringAt is l[i] as a string, "" when absent or not a string.
func stringAt(l []any, i int) string {
	if i < 0 || i >= len(l) {
		return ""
	}
	s, _ := l[i].(string)
	return s
}

// isCalendarDate: [year, month, day] as whole numbers naming a real day.
func isCalendarDate(d []any) bool {
	if len(d) != 3 {
		return false
	}
	var n [3]int
	for i, v := range d {
		f, ok := v.(float64)
		if !ok || f != float64(int(f)) {
			return false
		}
		n[i] = int(f)
	}
	t := time.Date(n[0], time.Month(n[1]), n[2], 0, 0, 0, 0, time.UTC)
	return n[0] >= 2000 && n[0] <= 9999 && t.Year() == n[0] && int(t.Month()) == n[1] && t.Day() == n[2]
}

// withholdUnconfirmedPrice keeps a list-page fare's price only when the
// booking token's own currency field names a currency and, if the page was
// asked in a currency, it is that one; the fare is then labelled with it.
// Otherwise the fare is shown unpriced, which ranking never takes as the
// cheapest (compareFlightPrices, results.go).
func withholdUnconfirmedPrice(f *models.FlightResult, stated, asked string) {
	if f.Price <= 0 {
		return
	}
	if stated != "" && (asked == "" || strings.EqualFold(stated, asked)) {
		f.Currency = stated
		return
	}
	f.Price, f.Currency = 0, ""
	f.Warnings = append(f.Warnings, listUnconfirmedCurrency)
}

// tokenCurrency is the currency a row's booking token states for its price.
// On every row of P2 and P4 the token's field 3 is the price, {1: amount in
// minor units, 2: decimals, 3: currency}, e.g. {8700, 2, "EUR"}. The token is
// read field by field, not scanned for any three capitals; "" when it is
// absent, unreadable or states no known currency there.
func tokenCurrency(row any) string {
	price := listAt(asList(row), 1)
	if len(price) < 2 {
		return ""
	}
	s, _ := price[1].(string)
	var raw []byte
	var err error
	// Every base64 form the row parser accepts (parse.go:299), URL-safe too.
	for _, enc := range []*base64.Encoding{base64.StdEncoding, base64.RawStdEncoding, base64.URLEncoding, base64.RawURLEncoding} {
		if raw, err = enc.DecodeString(s); err == nil {
			break
		}
	}
	if err != nil {
		return ""
	}
	quote, okQuote := protoField(raw, 3)
	code, okCode := protoField(quote, 3)
	if !okQuote || !okCode || len(code) != 3 || !isKnownCurrency(string(code)) {
		return ""
	}
	return string(code)
}
