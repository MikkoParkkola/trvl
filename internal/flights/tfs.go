package flights

// tfs.go encodes the `tfs` query parameter of Google Flights' public results
// page, https://www.google.com/travel/flights?tfs=<value>.
//
// Reference: fli by Punit Arani (github.com/punitarani/fli), MIT licence,
// commit f43a92d (v0.11.1), files fli/search/_proto.py (encode_tfs_segment,
// encode_tfs_payload, passenger_codes) and fli/search/_tfs.py (build_tfs,
// page_url). This Go code is a new implementation of the same wire format,
// written by hand with the standard library; fli's licence text: third_party/fli/LICENSE.
//
// The value is a protobuf message, URL-safe base64 (alphabet - and _) with
// the = padding stripped, as Google's own URLs carry it.
//
// Query parameters fli sends beside tfs (page_url), in this order:
//
//	tfs=<buildTfs output>
//	hl=<language>   interface language, fli default "en"
//	gl=<country>    country the search is made from, fli default "US"
//	curr=<ISO 4217> price currency; fli sends it only when set, otherwise
//	                Google picks the currency for the gl country
//
// fli sends no other parameter on the search page.
//
// Not mirrored from fli: carrier/alliance include and exclude (segment fields
// 6 and 7), layover airports and bounds (15, 17, 18), multi-airport origins,
// and the field-16 max-uint64 pin that only booking deep links carry. trvl's
// caller has no use for them yet.

import "encoding/base64"

// Top-level tfs message fields.
const (
	tfsFieldHeader1   = 1  // varint, always 28 (constant in every capture)
	tfsFieldHeader2   = 2  // varint, always 2 (constant in every capture)
	tfsFieldSegment   = 3  // length-delimited, one per travel direction, repeated
	tfsFieldPassenger = 8  // varint, one per traveller (tfsPassenger* codes), repeated
	tfsFieldCabin     = 9  // varint, cabin class (tfsCabin* values)
	tfsFieldConst14   = 14 // varint, always 1
	tfsFieldTripType  = 19 // varint, tfsTripRoundTrip or tfsTripOneWay

	tfsHeader1Value = 28
	tfsHeader2Value = 2
	tfsConst14Value = 1
)

// Segment (field 3) sub-fields.
const (
	tfsSegDate     = 2  // length-delimited, departure date YYYY-MM-DD
	tfsSegLeg      = 4  // length-delimited, pinned physical flight, repeated
	tfsSegMaxStops = 5  // varint, stop ceiling: 0 = nonstop, 1 = at most one stop; absent = any
	tfsSegCarrier  = 6  // length-delimited, airline IATA code or alliance name, e.g. "AY", "ONEWORLD"; repeated
	tfsSegOrigin   = 13 // length-delimited, tfsPlace message for the departure airport
	tfsSegDest     = 14 // length-delimited, tfsPlace message for the arrival airport
	tfsSegLayover  = 15 // length-delimited, IATA code of an airport the trip may connect at, repeated
	tfsSegMinWait  = 17 // varint, shortest layover in minutes
)

// Place (segment fields 13 and 14) sub-fields.
const (
	tfsPlaceKind    = 1 // varint, always tfsPlaceAirport here
	tfsPlaceCode    = 2 // length-delimited, IATA airport code
	tfsPlaceAirport = 1 // place kind value fli always writes: an airport code
)

// Pinned leg (segment field 4) sub-fields.
const (
	tfsLegOrigin       = 1 // length-delimited, departure airport IATA code
	tfsLegDate         = 2 // length-delimited, departure date YYYY-MM-DD
	tfsLegDest         = 3 // length-delimited, arrival airport IATA code
	tfsLegAirline      = 5 // length-delimited, airline IATA code, e.g. "KL"
	tfsLegFlightNumber = 6 // length-delimited, flight number without airline, e.g. "1167"
)

// Passenger codes for field 8. Transposing the two infant codes quotes a
// plausible wrong fare (lap infant ~10% of adult, own seat ~100%), per fli.
const (
	tfsPassengerAdult        = 1
	tfsPassengerChild        = 2
	tfsPassengerInfantOnLap  = 3
	tfsPassengerInfantInSeat = 4
)

// Cabin values for field 9.
const (
	tfsCabinEconomy        = 1
	tfsCabinPremiumEconomy = 2
	tfsCabinBusiness       = 3
	tfsCabinFirst          = 4
)

// Trip type values for field 19. Multi-city (3) is left out on purpose: fli
// found the page inlines no result rows for it.
const (
	tfsTripRoundTrip = 1
	tfsTripOneWay    = 2
)

// tfsSegment is one travel direction of the search.
type tfsSegment struct {
	Origins []string // IATA airport codes, one field-13 entry each, in order
	Dests   []string // IATA airport codes, one field-14 entry each, in order

	Date     string // YYYY-MM-DD
	MaxStops *int   // nil = any; 0 = nonstop; 1 = at most one stop
	Legs     []tfsLeg

	Carriers  []string // airline codes or alliance names; empty = any
	LayoverAt []string // airports the trip may connect at; empty = any
	MinWait   int      // shortest layover in minutes; 0 = any
}

// tfsLeg pins one physical flight inside a segment. On a round trip, pinning
// the chosen outbound's legs makes the page list return options for it.
type tfsLeg struct {
	Origin       string // IATA airport code
	Date         string // YYYY-MM-DD
	Dest         string // IATA airport code
	Airline      string // IATA airline code
	FlightNumber string // digits only, without the airline code
}

// buildTfs returns the tfs value for segments. passengers holds one
// tfsPassenger* code per traveller; empty means one adult, as in fli.
// cabin is a tfsCabin* value.
func buildTfs(segments []tfsSegment, oneWay bool, passengers []int, cabin int) string {
	var p []byte
	p = appendVarintField(p, tfsFieldHeader1, tfsHeader1Value)
	p = appendVarintField(p, tfsFieldHeader2, tfsHeader2Value)
	for _, s := range segments {
		p = appendBytesField(p, tfsFieldSegment, encodeTfsSegment(s))
	}
	if len(passengers) == 0 {
		passengers = []int{tfsPassengerAdult}
	}
	for _, kind := range passengers {
		p = appendVarintField(p, tfsFieldPassenger, varint(kind))
	}
	p = appendVarintField(p, tfsFieldCabin, varint(cabin))
	p = appendVarintField(p, tfsFieldConst14, tfsConst14Value)
	trip := uint64(tfsTripRoundTrip)
	if oneWay {
		trip = tfsTripOneWay
	}
	p = appendVarintField(p, tfsFieldTripType, trip)
	return base64.RawURLEncoding.EncodeToString(p)
}

// encodeTfsSegment writes the segment body in fli's field order: date, stop
// ceiling, pinned legs, origin, destination.
func encodeTfsSegment(s tfsSegment) []byte {
	var b []byte
	b = appendBytesField(b, tfsSegDate, []byte(s.Date))
	if s.MaxStops != nil {
		b = appendVarintField(b, tfsSegMaxStops, varint(*s.MaxStops))
	}
	for _, c := range s.Carriers {
		b = appendBytesField(b, tfsSegCarrier, []byte(c))
	}
	for _, l := range s.Legs {
		var leg []byte
		leg = appendBytesField(leg, tfsLegOrigin, []byte(l.Origin))
		leg = appendBytesField(leg, tfsLegDate, []byte(l.Date))
		leg = appendBytesField(leg, tfsLegDest, []byte(l.Dest))
		leg = appendBytesField(leg, tfsLegAirline, []byte(l.Airline))
		leg = appendBytesField(leg, tfsLegFlightNumber, []byte(l.FlightNumber))
		b = appendBytesField(b, tfsSegLeg, leg)
	}
	for _, o := range s.Origins {
		b = appendBytesField(b, tfsSegOrigin, encodeTfsPlace(o))
	}
	for _, d := range s.Dests {
		b = appendBytesField(b, tfsSegDest, encodeTfsPlace(d))
	}
	for _, a := range s.LayoverAt {
		b = appendBytesField(b, tfsSegLayover, []byte(a))
	}
	if s.MinWait > 0 {
		b = appendVarintField(b, tfsSegMinWait, varint(s.MinWait))
	}
	return b
}

func encodeTfsPlace(code string) []byte {
	b := appendVarintField(nil, tfsPlaceKind, tfsPlaceAirport)
	return appendBytesField(b, tfsPlaceCode, []byte(code))
}

// Protobuf wire types used here.
const (
	wireVarint = 0
	wireBytes  = 2
)

func appendVarint(b []byte, v uint64) []byte {
	for v >= 0x80 {
		b = append(b, byte(v)|0x80)
		v >>= 7
	}
	return append(b, byte(v))
}

// varint widens a protobuf field number, enum or length for the wire. Every
// value written here is a small constant or a count, never negative; a
// negative one would be a bug, so it encodes as 0 rather than wrapping.
func varint(n int) uint64 {
	if n < 0 {
		return 0
	}
	return uint64(n)
}

func appendVarintField(b []byte, field int, v uint64) []byte {
	b = appendVarint(b, varint(field)<<3|wireVarint)
	return appendVarint(b, v)
}

func appendBytesField(b []byte, field int, data []byte) []byte {
	b = appendVarint(b, varint(field)<<3|wireBytes)
	b = appendVarint(b, varint(len(data)))
	return append(b, data...)
}
