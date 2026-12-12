package models

import (
	"net/url"
	"path"
	"regexp"
	"strings"
	"time"
)

// BookingURLKind says what a booking link opens (MIK-11197).
//
//   - offer: the link reproduces THIS result at THIS price: it carries the
//     result's identity and the stay dates that set the price. Today only a
//     Booking.com property page with valid check-in and check-out dates
//     qualifies; guests are added to that link when known but not required.
//   - search: the link opens a list of results for the query.
//   - unknown: anything else, or not verified. Never guessed up to offer.
//
// A result with no link has no kind.
type BookingURLKind string

const (
	BookingURLOffer   BookingURLKind = "offer"
	BookingURLSearch  BookingURLKind = "search"
	BookingURLUnknown BookingURLKind = "unknown"
)

// searchLinkHosts maps each provider whose link builder was read, and builds
// only a route-and-date page (nothing identifying this result), to the host
// that page lives on. The link is a search only when it really points there.
// A provider is added only after its builder is verified; every other provider
// reports unknown.
var searchLinkHosts = map[string]string{
	// flights
	"ryanair": "ryanair.com", "wizzair": "wizzair.com", "norwegian": "norwegian.com",
	"vueling": "vueling.com", "transavia": "transavia.com",
	// ground
	"flixbus": "flixbus.com", "regiojet": "regiojet.com", "trenitalia": "lefrecce.it",
	"finnlines": "finnlines.com", "snalltaget": "snalltaget.se",
	"european_sleeper": "europeansleeper.eu", "oebb": "oebb.at", "vr": "vr.fi",
}

func hostIs(host, domain string) bool {
	return host == domain || strings.HasSuffix(host, "."+domain)
}

// pathUnder reports whether the cleaned path is prefix or lies below it, on a
// whole path segment (so /travel/flightsX is not under /travel/flights).
func pathUnder(p, prefix string) bool {
	p = path.Clean("/" + p)
	return p == prefix || strings.HasPrefix(p, prefix+"/")
}

// bookingPropertyPathRE is a Booking.com property page: /hotel/<country>/<page>.html
// (the page name may carry a language suffix such as .en-gb). Index pages are
// not property pages (see isBookingPropertyPath).
var bookingPropertyPathRE = regexp.MustCompile(`^/hotel/[a-z]{2}/[^/]+\.html$`)

func isBookingPropertyPath(p string) bool {
	p = path.Clean(p)
	return bookingPropertyPathRE.MatchString(p) && !strings.HasPrefix(path.Base(p), "index.")
}

// hasSegment reports whether the cleaned path has seg as a whole segment.
func hasSegment(p, seg string) bool {
	for _, s := range strings.Split(path.Clean("/"+p), "/") {
		if s == seg {
			return true
		}
	}
	return false
}

// IsBookingPropertyURL reports whether rawURL is an http(s) Booking.com property page.
func IsBookingPropertyURL(rawURL string) bool {
	u, err := url.Parse(rawURL)
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") &&
		hostIs(strings.ToLower(u.Hostname()), "booking.com") && isBookingPropertyPath(u.Path)
}

// validStay reports whether checkin and checkout are real ISO dates in order.
func validStay(checkIn, checkOut string) bool {
	in, err1 := time.Parse("2006-01-02", checkIn)
	out, err2 := time.Parse("2006-01-02", checkOut)
	return err1 == nil && err2 == nil && out.After(in)
}

// ClassifyBookingURL labels a booking link. The URL's own shape decides the
// hotel and Google links; for providers whose builder was verified the provider
// and the link's host decide. Everything else is unknown.
func ClassifyBookingURL(provider, rawURL string) BookingURLKind {
	if strings.TrimSpace(rawURL) == "" {
		return ""
	}
	u, err := url.Parse(rawURL)
	if err != nil || u.Hostname() == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return BookingURLUnknown
	}
	host := strings.ToLower(u.Hostname())
	switch {
	case hostIs(host, "google.com") && pathUnder(u.Path, "/travel/flights"):
		return BookingURLSearch
	case hostIs(host, "google.com") && pathUnder(u.Path, "/travel/hotels"):
		// An entity page names one property and is not verified, wherever the
		// entity segment sits (/travel/hotels/entity/<id>, /travel/hotels/Rome/entity/<id>).
		if hasSegment(u.Path, "entity") {
			return BookingURLUnknown
		}
		return BookingURLSearch
	case hostIs(host, "booking.com"):
		// Only a property page that carries a real stay reproduces the quote.
		q := u.Query()
		if isBookingPropertyPath(u.Path) && validStay(q.Get("checkin"), q.Get("checkout")) {
			return BookingURLOffer
		}
		return BookingURLUnknown
	}
	if domain, ok := searchLinkHosts[strings.ToLower(provider)]; ok && hostIs(host, domain) {
		return BookingURLSearch
	}
	return BookingURLUnknown
}

func annotateSources(sources []PriceSource) {
	for i := range sources {
		sources[i].BookingURLKind = ClassifyBookingURL(sources[i].Provider, sources[i].BookingURL)
	}
}

// AnnotateHotelBookingURLKinds labels every hotel link and its price sources.
func AnnotateHotelBookingURLKinds(hotels []HotelResult) {
	for i := range hotels {
		h := &hotels[i]
		annotateSources(h.Sources)
		h.BookingURLKind = ClassifyBookingURL(h.HeadlineProvider, h.BookingURL)
	}
}

// AnnotateFlightBookingURLKinds labels every flight link and its price sources.
func AnnotateFlightBookingURLKinds(flights []FlightResult) {
	for i := range flights {
		f := &flights[i]
		annotateSources(f.Sources)
		annotateSources(f.SegmentSources)
		f.BookingURLKind = ClassifyBookingURL(f.Provider, f.BookingURL)
	}
}

// AnnotateGroundBookingURLKinds labels every route link and its price sources.
func AnnotateGroundBookingURLKinds(routes []GroundRoute) {
	for i := range routes {
		r := &routes[i]
		annotateSources(r.Sources)
		r.BookingURLKind = ClassifyBookingURL(r.Provider, r.BookingURL)
	}
}
