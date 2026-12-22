package flights

import (
	"encoding/base64"
	"reflect"
	"testing"
)

// pbField is one decoded protobuf field: Varint for wire type 0, Bytes for 2.
type pbField struct {
	Num    int
	Varint uint64
	Bytes  []byte
}

// decodePB is a test-only decoder for the two wire types buildTfs writes.
func decodePB(t *testing.T, b []byte) []pbField {
	t.Helper()
	var out []pbField
	readVarint := func() uint64 {
		var v uint64
		for shift := 0; ; shift += 7 {
			if len(b) == 0 {
				t.Fatalf("truncated varint")
			}
			c := b[0]
			b = b[1:]
			v |= uint64(c&0x7f) << shift
			if c < 0x80 {
				return v
			}
		}
	}
	for len(b) > 0 {
		tag := readVarint()
		f := pbField{Num: int(tag >> 3)}
		switch tag & 7 {
		case wireVarint:
			f.Varint = readVarint()
		case wireBytes:
			n := int(readVarint())
			if n > len(b) {
				t.Fatalf("field %d: length %d beyond %d bytes", f.Num, n, len(b))
			}
			f.Bytes, b = b[:n], b[n:]
		default:
			t.Fatalf("field %d: unexpected wire type %d", f.Num, tag&7)
		}
		out = append(out, f)
	}
	return out
}

func vf(n int, v uint64) pbField { return pbField{Num: n, Varint: v} }
func bf(n int, s string) pbField { return pbField{Num: n, Bytes: []byte(s)} }
func place(t *testing.T, code string) []pbField {
	t.Helper()
	return []pbField{vf(tfsPlaceKind, tfsPlaceAirport), bf(tfsPlaceCode, code)}
}

// wantSeg is the decoded shape of one segment.
type wantSeg struct {
	Date     string
	MaxStops *int
	Legs     [][]pbField
	Origin   string
	Dest     string
}

func intp(i int) *int { return &i }

func checkTfs(t *testing.T, got string, segs []wantSeg, pax []uint64, cabin, trip uint64) {
	t.Helper()
	raw, err := base64.RawURLEncoding.DecodeString(got)
	if err != nil {
		t.Fatalf("not unpadded URL-safe base64: %v", err)
	}
	var want []pbField
	want = append(want, vf(tfsFieldHeader1, 28), vf(tfsFieldHeader2, 2))
	top := decodePB(t, raw)
	si := 0
	for _, f := range top {
		if f.Num != tfsFieldSegment {
			continue
		}
		if si >= len(segs) {
			t.Fatalf("more segments than %d", len(segs))
		}
		checkSeg(t, si, f.Bytes, segs[si])
		want = append(want, pbField{Num: tfsFieldSegment, Bytes: f.Bytes})
		si++
	}
	if si != len(segs) {
		t.Fatalf("got %d segments, want %d", si, len(segs))
	}
	for _, p := range pax {
		want = append(want, vf(tfsFieldPassenger, p))
	}
	want = append(want, vf(tfsFieldCabin, cabin), vf(tfsFieldConst14, 1), vf(tfsFieldTripType, trip))
	if !reflect.DeepEqual(top, want) {
		t.Fatalf("top-level fields\n got %+v\nwant %+v", top, want)
	}
}

func checkSeg(t *testing.T, i int, b []byte, w wantSeg) {
	t.Helper()
	want := []pbField{bf(tfsSegDate, w.Date)}
	if w.MaxStops != nil {
		want = append(want, vf(tfsSegMaxStops, uint64(*w.MaxStops)))
	}
	got := decodePB(t, b)
	// Expected order, as fli writes it: date, stops, legs, origin, dest.
	var legs [][]pbField
	for _, f := range got {
		if f.Num == tfsSegLeg {
			want = append(want, f)
			legs = append(legs, decodePB(t, f.Bytes))
		}
	}
	want = append(want,
		pbField{Num: tfsSegOrigin, Bytes: encodeTfsPlace(w.Origin)},
		pbField{Num: tfsSegDest, Bytes: encodeTfsPlace(w.Dest)})
	for _, f := range got {
		if f.Num == tfsSegOrigin || f.Num == tfsSegDest {
			code := w.Origin
			if f.Num == tfsSegDest {
				code = w.Dest
			}
			if g := decodePB(t, f.Bytes); !reflect.DeepEqual(g, place(t, code)) {
				t.Errorf("segment %d field %d = %+v, want airport %s", i, f.Num, g, code)
			}
		}
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("segment %d fields\n got %+v\nwant %+v", i, got, want)
	}
	if !reflect.DeepEqual(legs, w.Legs) {
		t.Fatalf("segment %d legs\n got %+v\nwant %+v", i, legs, w.Legs)
	}
}

func TestBuildTfsDecodes(t *testing.T) {
	klLeg := tfsLeg{Origin: "AMS", Date: "2026-05-10", Dest: "HEL", Airline: "KL", FlightNumber: "1167"}
	klLegFields := []pbField{
		bf(tfsLegOrigin, "AMS"), bf(tfsLegDate, "2026-05-10"), bf(tfsLegDest, "HEL"),
		bf(tfsLegAirline, "KL"), bf(tfsLegFlightNumber, "1167"),
	}
	tests := []struct {
		name   string
		segs   []tfsSegment
		oneWay bool
		pax    []int
		cabin  int
		want   []wantSeg
		wPax   []uint64
		wTrip  uint64
	}{
		{
			name:   "one-way, one adult, economy, any stops",
			segs:   []tfsSegment{{Origins: []string{"JFK"}, Dests: []string{"LHR"}, Date: "2026-03-01"}},
			oneWay: true, pax: []int{tfsPassengerAdult}, cabin: tfsCabinEconomy,
			want: []wantSeg{{Date: "2026-03-01", Origin: "JFK", Dest: "LHR"}},
			wPax: []uint64{1}, wTrip: tfsTripOneWay,
		},
		{
			name:   "one-way nonstop writes stop ceiling 0",
			segs:   []tfsSegment{{Origins: []string{"HEL"}, Dests: []string{"AMS"}, Date: "2026-04-02", MaxStops: intp(0)}},
			oneWay: true, pax: []int{tfsPassengerAdult}, cabin: tfsCabinEconomy,
			want: []wantSeg{{Date: "2026-04-02", MaxStops: intp(0), Origin: "HEL", Dest: "AMS"}},
			wPax: []uint64{1}, wTrip: tfsTripOneWay,
		},
		{
			name: "round trip, outbound pinned, one stop max",
			segs: []tfsSegment{
				{Origins: []string{"AMS"}, Dests: []string{"HEL"}, Date: "2026-05-10", MaxStops: intp(1), Legs: []tfsLeg{klLeg}},
				{Origins: []string{"HEL"}, Dests: []string{"AMS"}, Date: "2026-05-17", MaxStops: intp(1)},
			},
			oneWay: false, pax: []int{tfsPassengerAdult}, cabin: tfsCabinPremiumEconomy,
			want: []wantSeg{
				{Date: "2026-05-10", MaxStops: intp(1), Legs: [][]pbField{klLegFields}, Origin: "AMS", Dest: "HEL"},
				{Date: "2026-05-17", MaxStops: intp(1), Origin: "HEL", Dest: "AMS"},
			},
			wPax: []uint64{1}, wTrip: tfsTripRoundTrip,
		},
		{
			name:   "two adults and a child in business",
			segs:   []tfsSegment{{Origins: []string{"LHR"}, Dests: []string{"SIN"}, Date: "2026-06-01"}},
			oneWay: true, cabin: tfsCabinBusiness,
			pax:  []int{tfsPassengerAdult, tfsPassengerAdult, tfsPassengerChild},
			want: []wantSeg{{Date: "2026-06-01", Origin: "LHR", Dest: "SIN"}},
			wPax: []uint64{1, 1, 2}, wTrip: tfsTripOneWay,
		},
		{
			name:   "every passenger kind, first class",
			segs:   []tfsSegment{{Origins: []string{"JFK"}, Dests: []string{"LHR"}, Date: "2026-07-01"}},
			oneWay: true, cabin: tfsCabinFirst,
			pax:  []int{tfsPassengerAdult, tfsPassengerChild, tfsPassengerInfantOnLap, tfsPassengerInfantInSeat},
			want: []wantSeg{{Date: "2026-07-01", Origin: "JFK", Dest: "LHR"}},
			wPax: []uint64{1, 2, 3, 4}, wTrip: tfsTripOneWay,
		},
		{
			name:   "no passengers defaults to one adult",
			segs:   []tfsSegment{{Origins: []string{"JFK"}, Dests: []string{"LHR"}, Date: "2026-07-01"}},
			oneWay: true, cabin: tfsCabinEconomy,
			want: []wantSeg{{Date: "2026-07-01", Origin: "JFK", Dest: "LHR"}},
			wPax: []uint64{1}, wTrip: tfsTripOneWay,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := buildTfs(tt.segs, tt.oneWay, tt.pax, tt.cabin)
			checkTfs(t, got, tt.want, tt.wPax, uint64(tt.cabin), tt.wTrip)
		})
	}
}

// Golden values derived by hand from fli's encode_tfs_segment and
// encode_tfs_payload (tag = field<<3 | wire type; 2 = length-delimited).
//
// One-way JFK->LHR 2026-03-01, one adult, economy, any stops:
//
//	08 1c                 f1 = 28
//	10 02                 f2 = 2
//	1a 1e                 f3, segment, 30 bytes:
//	  12 0a "2026-03-01"    f3.2 date
//	  6a 07 08 01 12 03 "JFK"  f3.13 origin {kind 1, code}
//	  72 07 08 01 12 03 "LHR"  f3.14 dest
//	40 01                 f8 = adult
//	48 01                 f9 = economy
//	70 01                 f14 = 1
//	98 01 02              f19 = 2 (one-way; tag 152 is a two-byte varint)
//
// Round trip AMS<->HEL 10 and 17 May 2026, nonstop, outbound pinned to KL1167,
// two adults and a child, business: same envelope with two segments; the
// first is 1a 42 (66 bytes) holding 12 0a date, 28 00 (f3.5 = 0), then
// 22 20 leg {0a 03 "AMS", 12 0a date, 1a 03 "HEL", 2a 02 "KL", 32 04 "1167"},
// then origin and dest; the second is 1a 20 (32 bytes). Passengers 40 01
// 40 01 40 02, cabin 48 03, 70 01, trip 98 01 01 (round trip).
func TestBuildTfsGolden(t *testing.T) {
	oneWay := buildTfs([]tfsSegment{{Origins: []string{"JFK"}, Dests: []string{"LHR"}, Date: "2026-03-01"}},
		true, []int{tfsPassengerAdult}, tfsCabinEconomy)
	if want := "CBwQAhoeEgoyMDI2LTAzLTAxagcIARIDSkZLcgcIARIDTEhSQAFIAXABmAEC"; oneWay != want {
		t.Errorf("one-way golden\n got %s\nwant %s", oneWay, want)
	}

	round := buildTfs([]tfsSegment{
		{Origins: []string{"AMS"}, Dests: []string{"HEL"}, Date: "2026-05-10", MaxStops: intp(0), Legs: []tfsLeg{
			{Origin: "AMS", Date: "2026-05-10", Dest: "HEL", Airline: "KL", FlightNumber: "1167"},
		}},
		{Origins: []string{"HEL"}, Dests: []string{"AMS"}, Date: "2026-05-17", MaxStops: intp(0)},
	}, false, []int{tfsPassengerAdult, tfsPassengerAdult, tfsPassengerChild}, tfsCabinBusiness)
	want := "CBwQAhpCEgoyMDI2LTA1LTEwKAAiIAoDQU1TEgoyMDI2LTA1LTEwGgNIRUwqAktMMgQxMTY3agcIARIDQU1TcgcIARIDSEVM" +
		"GiASCjIwMjYtMDUtMTcoAGoHCAESA0hFTHIHCAESA0FNU0ABQAFAAkgDcAGYAQE"
	if round != want {
		t.Errorf("round-trip golden\n got %s\nwant %s", round, want)
	}
}
