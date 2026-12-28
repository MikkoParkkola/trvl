package flights

import (
	"context"
	"encoding/hex"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/batchexec"
	"github.com/MikkoParkkola/trvl/internal/models"
)

// MIK-11968: Google's page is asked for the airline, alliance and connecting
// airport, instead of trvl looking for them among the rows Google chose.

// The bytes are those the reference code (fli, encode_tfs_segment) lays out.
func TestTfsSegmentCarriesTheFilters(t *testing.T) {
	got := hex.EncodeToString(encodeTfsSegment(tfsSegment{
		Origins: []string{"HEL"}, Dests: []string{"JFK"}, Date: "2027-03-16",
		Carriers: []string{"AY", "ONEWORLD"}, LayoverAt: []string{"FRA", "MUC"}, MinWait: 90,
	}))
	const want = "120a323032372d30332d31363202415932084f4e45574f524c446a070801120348454c7207080112034a464b7a034652417a034d554388015a"
	if got != want {
		t.Errorf("segment\n got %s\nwant %s", got, want)
	}
}

func TestPageAddressCarriesTheFilters(t *testing.T) {
	address := func(opts SearchOptions) string {
		u, err := url.Parse(GooglePageURL("HEL", "JFK", "2027-03-16", opts))
		if err != nil {
			t.Fatal(err)
		}
		return u.Query().Get("tfs")
	}
	seg := func(from, to, date string, s tfsSegment) tfsSegment {
		s.Origins, s.Dests, s.Date = []string{from}, []string{to}, date
		return s
	}
	oneWay := func(s tfsSegment) string {
		return buildTfs([]tfsSegment{seg("HEL", "JFK", "2027-03-16", s)}, true, nil, tfsCabinEconomy)
	}
	bothWays := func(s tfsSegment) string {
		return buildTfs([]tfsSegment{seg("HEL", "JFK", "2027-03-16", s), seg("JFK", "HEL", "2027-03-23", s)}, false, nil, tfsCabinEconomy)
	}
	for _, c := range []struct {
		name, want string
		opts       SearchOptions
		local      string
	}{
		{"airlines, both ways", bothWays(tfsSegment{Carriers: []string{"AY", "BA"}}), SearchOptions{ReturnDate: "2027-03-23", Airlines: []string{"ay", " BA"}}, ""},
		{"alliance", oneWay(tfsSegment{Carriers: []string{"ONEWORLD"}}), SearchOptions{Alliances: []string{"oneworld"}}, ""},
		{"airline and alliance", oneWay(tfsSegment{Carriers: []string{"AY"}}), SearchOptions{Airlines: []string{"AY"}, Alliances: []string{"ONEWORLD"}}, "alliances"},
		{"layover, one way", oneWay(tfsSegment{LayoverAt: []string{"FRA"}, MinWait: 90}), SearchOptions{LayoverAt: []string{"fra"}, MinLayover: 90}, ""},
		{"layover on either way", bothWays(tfsSegment{}), SearchOptions{ReturnDate: "2027-03-23", LayoverAt: []string{"FRA"}}, "layovers"},
	} {
		if got := address(c.opts); got != c.want {
			t.Errorf("%s: tfs = %s, want %s", c.name, got, c.want)
		}
		if got := strings.Join(localPageFilters(c.opts), ","); got != c.local {
			t.Errorf("%s: said to be applied by trvl: %q, want %q", c.name, got, c.local)
		}
	}
}

func layoverTrip(at string, wait int) models.FlightResult {
	return models.FlightResult{Price: 100, Currency: "EUR", Stops: 1, Legs: []models.FlightLeg{
		{DepartureAirport: models.AirportInfo{Code: "HEL"}, ArrivalAirport: models.AirportInfo{Code: at}, AirlineCode: "LH"},
		{DepartureAirport: models.AirportInfo{Code: at}, ArrivalAirport: models.AirportInfo{Code: "JFK"}, AirlineCode: "LH", LayoverMinutes: wait},
	}}
}

// Whatever a source does with the filter, trvl still checks the rows.
func TestLayoverFilterIsCheckedOnTheRows(t *testing.T) {
	rows := []models.FlightResult{layoverTrip("FRA", 60), layoverTrip("FRA", 120), layoverTrip("MUC", 120)}
	kept := filterFlightResults(rows, SearchOptions{LayoverAt: []string{"FRA"}, MinLayover: 90})
	if len(kept) != 1 || kept[0].Legs[1].LayoverMinutes != 120 || kept[0].Legs[0].ArrivalAirport.Code != "FRA" {
		t.Errorf("kept %+v, want the two-hour stop in Frankfurt", kept)
	}
	nonstop := models.FlightResult{Price: 90, Currency: "EUR", Legs: []models.FlightLeg{{AirlineCode: "AY"}}}
	pairs := composeAllRoundTrips([]models.FlightResult{layoverTrip("FRA", 60)}, []models.FlightResult{nonstop}, SearchOptions{LayoverAt: []string{"FRA"}})
	if len(pairs) != 1 {
		t.Errorf("a layover on one way was not enough: %d pairs", len(pairs))
	}
	if pairs = composeAllRoundTrips([]models.FlightResult{nonstop}, []models.FlightResult{nonstop}, SearchOptions{LayoverAt: []string{"FRA"}}); len(pairs) != 0 {
		t.Error("a round trip without a layover was kept")
	}
}

func TestSourcesAskedForAConnectingAirport(t *testing.T) {
	opts := SearchOptions{LayoverAt: []string{"fra", "MUC"}}
	if got := buildKiwiSearchArgs("HEL", "JFK", "16/03/2027", "EUR", opts)["stopover_airports"]; got != "FRA,MUC" {
		t.Errorf("Kiwi asked for %v", got)
	}
	if skiplaggedEligibleOptions(opts) || skiplaggedEligibleOptions(SearchOptions{MinLayover: 90}) {
		t.Error("Skiplagged does not say where a trip connects, so it must not be asked")
	}
}

// A round-trip fare a source sells as one goes through the layover filter too.
func TestLayoverFilterReachesNativeRoundTrips(t *testing.T) {
	seg := func(from, to, dep, arr string) kiwiSegment {
		return kiwiSegment{From: from, To: to, DepartureTime: dep, ArrivalTime: arr, Carrier: "VY", FlightNumber: "2"}
	}
	fare := mapKiwiItinerary(kiwiItinerary{Price: 60,
		Outbound: &kiwiLeg{From: "AMS", To: "BCN", Segments: []kiwiSegment{seg("AMS", "BCN", "2027-04-08T07:00", "2027-04-08T09:20")}},
		Inbound: &kiwiLeg{From: "BCN", To: "AMS", Stops: 1, Segments: []kiwiSegment{
			seg("BCN", "MAD", "2027-04-15T10:00", "2027-04-15T11:20"),
			seg("MAD", "AMS", "2027-04-15T13:00", "2027-04-15T15:40"),
		}},
	}, "EUR")
	orig := searchSkiplaggedNativeRT
	searchSkiplaggedNativeRT = func(context.Context, *batchexec.Client, string, string, string, string, SearchOptions, string) ([]models.FlightResult, []models.ProviderStatus) {
		return []models.FlightResult{fare}, nil
	}
	t.Cleanup(func() { searchSkiplaggedNativeRT = orig })
	for _, c := range []struct {
		opts SearchOptions
		kept bool
	}{
		{SearchOptions{LayoverAt: []string{"MAD"}, MinLayover: 90}, true},
		{SearchOptions{LayoverAt: []string{"FRA"}}, false},
		{SearchOptions{MinLayover: 180}, false},
	} {
		c.opts.ReturnDate, c.opts.afklmNewProvider = "2027-04-15", noAFKLM
		res, err := searchRoundTripComposed(WithoutGooglePage(t.Context()), batchexec.NewTestClient("http://127.0.0.1:0"), "AMS", "BCN", "2027-04-08", c.opts)
		if kept := err == nil && slices.ContainsFunc(res.Flights, func(f models.FlightResult) bool { return f.Provider == "kiwi" }); kept != c.kept {
			t.Errorf("layover at %v of %d minutes: fare shown %v, want %v (%v)", c.opts.LayoverAt, c.opts.MinLayover, kept, c.kept, err)
		}
	}
}

// A leg through the wanted airport must reach the pairing even when more
// cheaper legs than the shortlist holds do not touch it.
func TestAFittingLegIsNotLostToCheaperOnes(t *testing.T) {
	leg := func(from, to string) models.FlightLeg {
		return models.FlightLeg{DepartureAirport: models.AirportInfo{Code: from}, ArrivalAirport: models.AirportInfo{Code: to}, LayoverMinutes: 120}
	}
	flight := func(price float64, legs ...models.FlightLeg) models.FlightResult {
		return models.FlightResult{Price: price, Currency: "EUR", Legs: legs}
	}
	var out []models.FlightResult
	for i := range roundTripLegCandidates + 2 {
		out = append(out, flight(float64(100+i), leg("HEL", "IST"), leg("IST", "BKK")))
	}
	out = append(out, flight(490, leg("HEL", "DOH"), leg("DOH", "BKK")))
	in := []models.FlightResult{flight(300, leg("BKK", "HEL"))}

	got := composeAllRoundTrips(out, in, SearchOptions{ReturnDate: "2027-03-23", LayoverAt: []string{"DOH"}})
	if len(got) != 1 || got[0].Price != 790 {
		t.Errorf("round trips via DOH = %+v, want the one at 790", got)
	}
}

// The link opens the search that found the fare, filters included.
func TestAFilteredFareLinksToTheFilteredPage(t *testing.T) {
	for _, c := range []struct {
		name string
		opts SearchOptions
	}{
		{"no filter", SearchOptions{}},
		{"layover", SearchOptions{LayoverAt: []string{"DOH"}}},
		{"alliance", SearchOptions{Alliances: []string{"ONEWORLD"}}},
	} {
		want := GooglePageURL("HEL", "BKK", "2027-03-10", c.opts)
		if c.name == "no filter" {
			want = buildFlightBookingURL("HEL", "BKK", "2027-03-10", "", "")
		}
		if got := pageLink("HEL", "BKK", "2027-03-10", c.opts); got != want {
			t.Errorf("%s: link = %s, want %s", c.name, got, want)
		}
	}
}
