// Package inboxparser turns raw RFC-822 confirmation emails into structured
// trip artifacts. It reads the schema.org reservation markup that airlines,
// hotels and rail companies put in their mails, and falls back to the text of
// mails from a few known providers (KLM, Booking.com, Airbnb).
//
// Parsing is a pure function over the raw message bytes: no network access, no
// live mailbox fetch.
package inboxparser

import (
	"slices"
	"strings"
	"time"

	"github.com/MikkoParkkola/trvl/internal/trips"
	"golang.org/x/net/html"
)

// Reservation is one booking with its legs.
type Reservation struct {
	Record trips.ImportedRecord
	Legs   []trips.TripLeg
	sent   time.Time // of the mail it came in; zero if not stated
}

// routeFromLegs sets the record's date and places from the first leg.
func (r *Reservation) routeFromLegs() {
	first := r.Legs[0]
	r.Record.From, r.Record.To, r.Record.TravelDate = first.From, first.To, day(first.StartTime)
}

// day returns the date of a leg time.
func day(s string) string { return s[:min(len(s), len(time.DateOnly))] }

// priceSingleLeg copies the booking's price to its leg when there is only one.
// With several, each leg would count the total again.
func (r *Reservation) priceSingleLeg() {
	if len(r.Legs) == 1 {
		r.Legs[0].Price, r.Legs[0].Currency = r.Record.Price, r.Record.Currency
	}
}

// NotImported is a booking that was recognised but is not a confirmed trip.
type NotImported struct {
	Type      string `json:"type"`
	Provider  string `json:"provider,omitempty"`
	Reference string `json:"reference,omitempty"`
	Start     string `json:"start,omitempty"`
	Status    string `json:"status"` // "cancelled", "hold", "incomplete", ...
	// StillInTrip is set when the trip being imported into holds this leg. It
	// is reported, not removed.
	StillInTrip bool `json:"still_in_trip,omitempty"`
	whole       bool // about the whole booking, not one leg of it
	sent        time.Time
}

const (
	cancelled  = "cancelled"
	incomplete = "incomplete"
)

// Result is what one mail holds.
type Result struct {
	Reservations []Reservation
	NotImported  []NotImported
}

func (r *Result) add(o Result) {
	r.Reservations = append(r.Reservations, o.Reservations...)
	r.NotImported = append(r.NotImported, o.NotImported...)
}

// unsettled reports whether r leaves the mail's text worth reading. A booking
// that is cancelled or on hold must not be read again as a confirmed one.
func (r Result) unsettled() bool {
	return len(r.Reservations) == 0 && !slices.ContainsFunc(r.NotImported, func(n NotImported) bool { return n.Status != incomplete })
}

func (r Result) empty() bool { return len(r.Reservations) == 0 && len(r.NotImported) == 0 }

// Parse reads one raw mail. A mail without a booking, or one that cannot be
// read, gives an empty Result.
func Parse(raw []byte) Result { return parse(raw, 0) }

func parse(raw []byte, depth int) Result {
	msg, err := decodeMessage(raw, depth)
	if err != nil {
		return Result{}
	}
	res := fromMarkup(msg.html)
	if res.unsettled() {
		if text := fromText(msg); !text.empty() {
			res = text
		}
	}
	for i := range res.Reservations {
		res.Reservations[i].sent = msg.date
	}
	for i := range res.NotImported {
		res.NotImported[i].sent = msg.date
	}
	if res.unsettled() {
		var attached Result
		for _, f := range msg.forwarded {
			if f.depth <= maxNesting {
				attached.add(parse(f.raw, f.depth))
			}
		}
		if !attached.empty() {
			res = attached
		}
	}
	return res
}

// fromText tries the known providers on the plain part, then on the HTML's text.
func fromText(msg message) Result {
	bodies := append([]string(nil), msg.plain...)
	for _, page := range msg.html {
		bodies = append(bodies, htmlText(page))
	}
	for _, body := range bodies {
		fields := messageFields{from: strings.ToLower(msg.from), subject: msg.subject, body: body}
		for _, p := range providers {
			if !p.matches(fields) {
				continue
			}
			if rec, legs, ok := p.parse(fields); ok {
				if saysCancelled(msg.subject) {
					return Result{NotImported: []NotImported{{Type: rec.Type, Provider: rec.Provider, Reference: rec.Reference, Start: legs[0].StartTime, Status: cancelled}}}
				}
				r := Reservation{Record: rec, Legs: legs}
				r.Record.Price, r.Record.Currency = textTotal(body)
				r.priceSingleLeg()
				return Result{Reservations: []Reservation{r}}
			}
		}
	}
	return Result{}
}

// saysCancelled reads only the subject: "free cancellation" stands in many
// bodies. "Replacement for your cancelled flight" is a confirmation.
func saysCancelled(subject string) bool {
	return containsAny(subject, "cancelled", "canceled", "cancellation", "cancelation") &&
		!containsAny(subject, "free cancel", "cancellation policy", "replacement", "rebooked", "rebooking", "new flight", "new booking", "new itinerary")
}

// htmlText gives the page's text with a line per block, and a line per table
// row, so that a label and its value in the next cell stay together.
func htmlText(page string) string {
	doc, err := html.Parse(strings.NewReader(page))
	if err != nil {
		return ""
	}
	var sb strings.Builder
	var walk func(n *html.Node, inRow bool)
	walk = func(n *html.Node, inRow bool) {
		end := ""
		switch {
		case n.Type == html.TextNode:
			sb.WriteString(strings.NewReplacer("\n", " ", "\r", " ").Replace(n.Data))
			return
		case n.Type != html.ElementNode:
		case n.Data == "script" || n.Data == "style" || n.Data == "head":
			return
		case n.Data == "tr":
			cells := 0
			for c := range n.ChildNodes() {
				if c.Data == "td" || c.Data == "th" {
					cells++
				}
			}
			inRow, end = cells > 1, "\n"
		case blockElements[n.Data]:
			if end = "\n"; inRow {
				end = " "
			}
		}
		sb.WriteString(end)
		for c := range n.ChildNodes() {
			walk(c, inRow)
		}
		sb.WriteString(end)
	}
	walk(doc, false)
	return sb.String()
}

var blockElements = map[string]bool{
	"p": true, "div": true, "br": true, "li": true, "td": true, "th": true, "table": true,
	"h1": true, "h2": true, "h3": true, "h4": true, "h5": true, "h6": true,
}

// messageFields holds the normalised parts of a message a provider parser reads.
type messageFields struct {
	from    string // lower-cased From header
	subject string // raw Subject header
	body    string // decoded body text
}

// provider describes one recognisable confirmation source.
type provider struct {
	// matches reports whether this provider recognises the message.
	matches func(messageFields) bool
	// parse extracts the record and legs once matched. It returns ok=false if
	// the message matched the provider but lacked the minimum fields.
	parse func(messageFields) (trips.ImportedRecord, []trips.TripLeg, bool)
}

// providers is the ordered detection chain. The first match wins.
var providers = []provider{klmProvider, bookingProvider, airbnbProvider}

// containsAny reports whether haystack contains any of the (case-insensitive)
// needles.
func containsAny(haystack string, needles ...string) bool {
	low := strings.ToLower(haystack)
	for _, n := range needles {
		if strings.Contains(low, strings.ToLower(n)) {
			return true
		}
	}
	return false
}

// firstMatch returns the first capture group of the first line matching the
// given prefix label (e.g. "Confirmation:"). It is a small, dependency-free
// alternative to regular expressions for the simple "Label: value" lines used
// in the fixtures.
func valueAfter(body, label string) string {
	for _, line := range strings.Split(body, "\n") {
		trimmed := strings.TrimSpace(line)
		if idx := indexFold(trimmed, label); idx == 0 {
			return CleanText(trimmed[len(label):])
		}
	}
	return ""
}

// indexFold returns the index of sub in s using case-insensitive comparison,
// or -1. It only needs to report a leading match, so a prefix check suffices.
func indexFold(s, sub string) int {
	if len(sub) > len(s) {
		return -1
	}
	if strings.EqualFold(s[:len(sub)], sub) {
		return 0
	}
	return -1
}

// parseFlexibleTime parses the date/time formats used in the fixtures and
// returns an ISO-8601 string suitable for a TripLeg, plus the date portion.
// Returns ok=false when no format matches.
func parseFlexibleTime(s string) (iso string, date string, ok bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return "", "", false
	}
	formats := []string{
		"2006-01-02T15:04",
		"2006-01-02 15:04",
		"2006-01-02T15:04:05",
		"2006-01-02",
		"02 Jan 2006 15:04",
		"02 Jan 2006",
		"Jan 2, 2006",
	}
	for _, f := range formats {
		if t, err := time.Parse(f, s); err == nil {
			hasTime := strings.ContainsAny(s, ":")
			if hasTime {
				iso = t.Format("2006-01-02T15:04")
			} else {
				iso = t.Format("2006-01-02")
			}
			return iso, t.Format("2006-01-02"), true
		}
	}
	return "", "", false
}
