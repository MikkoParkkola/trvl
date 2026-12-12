package models

import (
	"net/url"
	"strings"
)

// BookingURLKind says what a booking link opens (MIK-11197).
//
//   - offer: the link reproduces THIS result at THIS price: it carries the
//     result's identity and the query that sets the price (stay dates, guests).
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

// searchLinkProviders are the providers whose booking link builder was read and
// builds only a route-and-date page (no identity of the result), so the link is
// a search. A provider is added here only after its builder is verified; every
// other provider reports unknown.
var searchLinkProviders = map[string]bool{
	// flights
	"ryanair": true, "wizzair": true, "norwegian": true, "vueling": true, "transavia": true,
	// ground
	"flixbus": true, "regiojet": true, "trenitalia": true, "finnlines": true,
	"snalltaget": true, "european_sleeper": true, "oebb": true, "vr": true,
}

func hostIs(host, domain string) bool {
	return host == domain || strings.HasSuffix(host, "."+domain)
}

// ClassifyBookingURL labels a booking link. The URL's own shape decides the
// hotel and Google links; for providers whose builder was verified the provider
// decides. Everything else is unknown.
func ClassifyBookingURL(provider, rawURL string) BookingURLKind {
	if strings.TrimSpace(rawURL) == "" {
		return ""
	}
	u, err := url.Parse(rawURL)
	if err != nil || u.Hostname() == "" {
		return BookingURLUnknown
	}
	host := strings.ToLower(u.Hostname())
	switch {
	case hostIs(host, "google.com") && strings.HasPrefix(u.Path, "/travel/flights"):
		return BookingURLSearch
	case hostIs(host, "google.com") && strings.HasPrefix(u.Path, "/travel/hotels/entity"):
		return BookingURLUnknown
	case hostIs(host, "google.com") && strings.HasPrefix(u.Path, "/travel/hotels"):
		return BookingURLSearch
	case hostIs(host, "booking.com") && strings.HasPrefix(u.Path, "/hotel/"):
		if q := u.Query(); q.Get("checkin") != "" && q.Get("checkout") != "" {
			return BookingURLOffer
		}
		return BookingURLUnknown
	}
	if searchLinkProviders[provider] {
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
