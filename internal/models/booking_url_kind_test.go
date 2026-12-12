package models

import "testing"

// MIK-11197: every booking link says whether it reproduces this result at this
// price (offer), opens a results list for the query (search), or is not
// verified (unknown). Offer is never a guess.
func TestClassifyBookingURL(t *testing.T) {
	tests := []struct {
		name     string
		provider string
		url      string
		want     BookingURLKind
	}{
		{"no link, no kind", "booking", "", ""},
		{"google hotels results page", "google_hotels", "https://www.google.com/travel/hotels/Rome?q=Rome+hotels&dates=2027-03-01,2027-03-03", BookingURLSearch},
		{"google hotels entity page is not verified", "google_hotels", "https://www.google.com/travel/hotels/entity/abc123?dates=2027-03-01,2027-03-03", BookingURLUnknown},
		{"google hotels entity page under a location", "google_hotels", "https://www.google.com/travel/hotels/Rome/entity/abc123?dates=2027-03-01,2027-03-03", BookingURLUnknown},
		{"booking.com index page with dates", "booking", "https://www.booking.com/hotel/it/index.html?checkin=2027-03-01&checkout=2027-03-03", BookingURLUnknown},
		{"booking.com bare country page", "booking", "https://www.booking.com/hotel/it.html?checkin=2027-03-01&checkout=2027-03-03", BookingURLUnknown},
		{"non-http scheme is unknown", "booking", "ftp://www.booking.com/hotel/it/hotel-roma.html?checkin=2027-03-01&checkout=2027-03-03", BookingURLUnknown},
		{"provider name case does not matter", "Ryanair", "https://www.ryanair.com/gb/en/trip/flights/select?dateOut=2027-03-01", BookingURLSearch},
		{"google flights results page", "", "https://www.google.com/travel/flights?q=Flights+to+BCN+from+HEL+on+2027-03-01", BookingURLSearch},
		{"booking.com property with both dates is this result at this price", "booking", "https://www.booking.com/hotel/it/hotel-roma.html?checkin=2027-03-01&checkout=2027-03-03&group_adults=2", BookingURLOffer},
		{"booking.com property without dates is not verified", "booking", "https://www.booking.com/hotel/it/hotel-roma.html", BookingURLUnknown},
		{"booking.com property with one date is not verified", "booking", "https://www.booking.com/hotel/it/hotel-roma.html?checkin=2027-03-01", BookingURLUnknown},
		{"booking.com not a date", "booking", "https://www.booking.com/hotel/it/hotel-roma.html?checkin=soon&checkout=later", BookingURLUnknown},
		{"booking.com impossible date", "booking", "https://www.booking.com/hotel/it/hotel-roma.html?checkin=2027-02-30&checkout=2027-03-03", BookingURLUnknown},
		{"booking.com reversed dates", "booking", "https://www.booking.com/hotel/it/hotel-roma.html?checkin=2027-03-03&checkout=2027-03-01", BookingURLUnknown},
		{"booking.com same-day stay", "booking", "https://www.booking.com/hotel/it/hotel-roma.html?checkin=2027-03-01&checkout=2027-03-01", BookingURLUnknown},
		{"booking.com not a property path", "booking", "https://www.booking.com/hotel/index.html?checkin=2027-03-01&checkout=2027-03-03", BookingURLUnknown},
		{"booking.com other section with dates", "booking", "https://www.booking.com/searchresults.html?checkin=2027-03-01&checkout=2027-03-03", BookingURLUnknown},
		{"booking.com property path traversal is cleaned", "booking", "https://www.booking.com/hotel/it/../../x/y.html?checkin=2027-03-01&checkout=2027-03-03", BookingURLUnknown},
		{"lookalike host is not booking.com", "booking", "https://www.booking.com.evil.example/hotel/it/hotel-roma.html?checkin=2027-03-01&checkout=2027-03-03", BookingURLUnknown},
		{"google path boundary: not a google flights page", "", "https://www.google.com/travel/flightsX?q=1", BookingURLUnknown},
		{"ryanair link on the wrong host is not verified", "ryanair", "https://evil.example/trip/flights/select?dateOut=2027-03-01", BookingURLUnknown},
		{"booking.com search results page", "booking", "https://www.booking.com/searchresults.html?ss=Rome", BookingURLUnknown},
		{"ryanair route and date page", "ryanair", "https://www.ryanair.com/gb/en/trip/flights/select?adults=1&dateOut=2027-03-01&originIata=HEL&destinationIata=BCN", BookingURLSearch},
		{"wizzair route and date page", "wizzair", "https://www.wizzair.com/en-gb/flights/select?departureDate=2027-03-01&origin=HEL", BookingURLSearch},
		{"flixbus search page", "flixbus", "https://shop.flixbus.com/search?departureCity=a&arrivalCity=b&rideDate=2027-03-01", BookingURLSearch},
		{"regiojet results page", "regiojet", "https://www.regiojet.com/en/results/1/2/2027-03-01", BookingURLSearch},
		{"an unverified provider is unknown, never offer", "skiplagged", "https://skiplagged.com/flights/HEL/BCN/2027-03-01", BookingURLUnknown},
		{"an unlisted ground provider is unknown", "dfds", "https://www.dfds.com/en/passenger-ferries", BookingURLUnknown},
		{"garbage url is unknown", "ryanair", "::not a url::", BookingURLUnknown},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := ClassifyBookingURL(tt.provider, tt.url); got != tt.want {
				t.Fatalf("ClassifyBookingURL(%q, %q) = %q, want %q", tt.provider, tt.url, got, tt.want)
			}
		})
	}
}

func TestAnnotateHotelBookingURLKinds(t *testing.T) {
	hotels := []HotelResult{
		{Name: "google", BookingURL: "https://www.google.com/travel/hotels/Rome?q=Rome+hotels&dates=2027-03-01,2027-03-03",
			Sources: []PriceSource{{Provider: "google_hotels", BookingURL: "https://www.google.com/travel/hotels/Rome?q=Rome+hotels&dates=2027-03-01,2027-03-03"}}},
		{Name: "booking", HeadlineProvider: "booking", BookingURL: "https://www.booking.com/hotel/it/x.html?checkin=2027-03-01&checkout=2027-03-03",
			Sources: []PriceSource{{Provider: "booking", BookingURL: "https://www.booking.com/hotel/it/x.html?checkin=2027-03-01&checkout=2027-03-03"}, {Provider: "agoda"}}},
		{Name: "no link"},
	}
	AnnotateHotelBookingURLKinds(hotels)
	if hotels[0].BookingURLKind != BookingURLSearch || hotels[0].Sources[0].BookingURLKind != BookingURLSearch {
		t.Errorf("google hotel: %q / %q, want search", hotels[0].BookingURLKind, hotels[0].Sources[0].BookingURLKind)
	}
	if hotels[1].BookingURLKind != BookingURLOffer || hotels[1].Sources[0].BookingURLKind != BookingURLOffer {
		t.Errorf("booking hotel: %q / %q, want offer", hotels[1].BookingURLKind, hotels[1].Sources[0].BookingURLKind)
	}
	if hotels[1].Sources[1].BookingURLKind != "" {
		t.Errorf("a source with no link must have no kind, got %q", hotels[1].Sources[1].BookingURLKind)
	}
	if hotels[2].BookingURLKind != "" {
		t.Errorf("a hotel with no link must have no kind, got %q", hotels[2].BookingURLKind)
	}
}

func TestAnnotateFlightAndGroundBookingURLKinds(t *testing.T) {
	flights := []FlightResult{
		{Provider: "ryanair", BookingURL: "https://www.ryanair.com/gb/en/trip/flights/select?dateOut=2027-03-01"},
		{Provider: "skiplagged", BookingURL: "https://skiplagged.com/x"},
		{Provider: "kiwi"},
	}
	AnnotateFlightBookingURLKinds(flights)
	if flights[0].BookingURLKind != BookingURLSearch || flights[1].BookingURLKind != BookingURLUnknown || flights[2].BookingURLKind != "" {
		t.Errorf("flight kinds = %q, %q, %q", flights[0].BookingURLKind, flights[1].BookingURLKind, flights[2].BookingURLKind)
	}
	// Per-leg price sources of a split itinerary are labelled too.
	segs := []FlightResult{{Provider: "ryanair", SegmentSources: []PriceSource{
		{Provider: "ryanair", BookingURL: "https://www.ryanair.com/gb/en/trip/flights/select?dateOut=2027-03-01"},
		{Provider: "kiwi"},
	}}}
	AnnotateFlightBookingURLKinds(segs)
	if segs[0].SegmentSources[0].BookingURLKind != BookingURLSearch || segs[0].SegmentSources[1].BookingURLKind != "" {
		t.Errorf("segment source kinds = %q, %q", segs[0].SegmentSources[0].BookingURLKind, segs[0].SegmentSources[1].BookingURLKind)
	}
	routes := []GroundRoute{
		{Provider: "flixbus", BookingURL: "https://shop.flixbus.com/search?departureCity=a&arrivalCity=b&rideDate=2027-03-01",
			Sources: []PriceSource{{Provider: "flixbus", BookingURL: "https://shop.flixbus.com/search?departureCity=a&arrivalCity=b&rideDate=2027-03-01"}}},
		{Provider: "dfds", BookingURL: "https://www.dfds.com/x"},
	}
	AnnotateGroundBookingURLKinds(routes)
	if routes[0].BookingURLKind != BookingURLSearch || routes[0].Sources[0].BookingURLKind != BookingURLSearch || routes[1].BookingURLKind != BookingURLUnknown {
		t.Errorf("ground kinds = %q / %q, %q", routes[0].BookingURLKind, routes[0].Sources[0].BookingURLKind, routes[1].BookingURLKind)
	}
}
