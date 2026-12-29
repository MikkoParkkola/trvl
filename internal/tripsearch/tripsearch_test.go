package tripsearch

import (
	"context"
	"errors"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/flights"
	"github.com/MikkoParkkola/trvl/internal/models"
	"github.com/MikkoParkkola/trvl/internal/preferences"
)

// mkPrefs is a test helper returning an in-memory preferences snapshot so we
// never touch disk.
func mkPrefs() *preferences.Preferences {
	return &preferences.Preferences{
		HomeAirports: []string{"AMS"},
		NearbyAirports: map[string][]string{
			"AMS": {"EIN"},
			"HEL": {"TKU", "TMP"},
		},
		EarlyConnectionFloor: "10:00",
		LoungeCards:          []string{"PP"},
	}
}

func TestExpandOrigins_HomeAppliesFan(t *testing.T) {
	prefs := mkPrefs()
	out, err := ExpandOrigins("home", prefs)
	if err != nil {
		t.Fatalf("ExpandOrigins: %v", err)
	}
	got := map[string]bool{}
	for _, o := range out {
		got[o] = true
	}
	if !got["AMS"] || !got["EIN"] {
		t.Errorf("expected AMS + EIN, got %v", out)
	}
}

func TestExpandOrigins_ExplicitStillFans(t *testing.T) {
	prefs := mkPrefs()
	out, err := ExpandOrigins("HEL", prefs)
	if err != nil {
		t.Fatalf("ExpandOrigins: %v", err)
	}
	got := map[string]bool{}
	for _, o := range out {
		got[o] = true
	}
	if !got["HEL"] || !got["TKU"] || !got["TMP"] {
		t.Errorf("explicit HEL should fan to TKU/TMP, got %v", out)
	}
}

func TestAddRailFlyOrigins_AMSAddsBelgium(t *testing.T) {
	out := AddRailFlyOrigins([]string{"AMS"})
	want := map[string]bool{"AMS": true, "ZYR": true, "ZWE": true}
	for k := range want {
		found := false
		for _, o := range out {
			if o == k {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("missing %s from rail-fly expansion: %v", k, out)
		}
	}
}

func TestAddRailFlyOrigins_NoAMSNoChange(t *testing.T) {
	in := []string{"HEL", "TKU"}
	out := AddRailFlyOrigins(in)
	if len(out) != len(in) {
		t.Errorf("non-AMS should be unchanged: %v", out)
	}
}

func TestApplyFilters_LoungeRequiredDropsUncovered(t *testing.T) {
	prefs := mkPrefs()
	flts := []models.FlightResult{
		{
			Price: 100,
			Legs: []models.FlightLeg{
				{DepartureAirport: models.AirportInfo{Code: "HEL"}, ArrivalAirport: models.AirportInfo{Code: "XYZ"}, DepartureTime: "2026-06-01T18:00"},
				{DepartureAirport: models.AirportInfo{Code: "XYZ"}, ArrivalAirport: models.AirportInfo{Code: "PRG"}, DepartureTime: "2026-06-01T21:00", LayoverMinutes: 180},
			},
		},
	}
	old := hasLounge
	t.Cleanup(func() { hasLounge = old })
	hasLounge = func(_ context.Context, airport string) (bool, error) { return airport != "XYZ", nil }
	req := Request{LoungeRequired: true}
	out, log := ApplyFilters(context.Background(), flts, req, prefs)
	if log.LoungeAccess.Dropped != 1 {
		t.Errorf("expected 1 drop by lounge filter, got %+v", log.LoungeAccess)
	}
	if len(out) != 0 {
		t.Errorf("expected all flights dropped, got %d", len(out))
	}
}

func TestApplyFilters_NoEarlyConnectionDropsEarly(t *testing.T) {
	prefs := mkPrefs()
	flts := []models.FlightResult{
		// Overnight 10h at AMS, next leg 08:00 — too early.
		{
			Price: 100,
			Legs: []models.FlightLeg{
				{DepartureAirport: models.AirportInfo{Code: "HEL"}, ArrivalAirport: models.AirportInfo{Code: "AMS"}, DepartureTime: "2026-06-01T22:00"},
				{DepartureAirport: models.AirportInfo{Code: "AMS"}, ArrivalAirport: models.AirportInfo{Code: "PRG"}, DepartureTime: "2026-06-02T08:00", LayoverMinutes: 600},
			},
		},
	}
	req := Request{NoEarlyConnection: true}
	out, log := ApplyFilters(context.Background(), flts, req, prefs)
	if log.NoEarlyConnection.Dropped != 1 {
		t.Errorf("expected 1 drop, got %+v", log.NoEarlyConnection)
	}
	if len(out) != 0 {
		t.Errorf("early-morning connection should be dropped")
	}
}

func TestSearch_FullPipelineWithFakeSearch(t *testing.T) {
	prefs := mkPrefs()

	// Fake search returns two bundles at different prices; cheaper should
	// come first after ranking.
	fakeSearch := func(ctx context.Context, origins, dests []string, date string, opts flights.SearchOptions) (*models.FlightSearchResult, error) {
		return &models.FlightSearchResult{
			Success:  true,
			TripType: "round_trip",
			Flights: []models.FlightResult{
				{Price: 200, Currency: "EUR", Legs: []models.FlightLeg{
					{DepartureAirport: models.AirportInfo{Code: "AMS"}, ArrivalAirport: models.AirportInfo{Code: "PRG"}, DepartureTime: "2026-04-23T14:00"},
				}},
				{Price: 150, Currency: "EUR", Legs: []models.FlightLeg{
					{DepartureAirport: models.AirportInfo{Code: "BRU"}, ArrivalAirport: models.AirportInfo{Code: "PRG"}, DepartureTime: "2026-04-23T16:30"},
				}},
			},
			Count: 2,
		}, nil
	}

	progressSeen := []string{}
	progress := func(stage string, _, _ int) {
		progressSeen = append(progressSeen, stage)
	}

	req := Request{
		Origin:              "home",
		Destination:         "PRG",
		Date:                "2026-04-23",
		ReturnDate:          "2026-06-03",
		TopN:                2,
		PreferencesOverride: prefs,
	}
	res, err := Search(context.Background(), req, fakeSearch, progress)
	if err != nil {
		t.Fatalf("Hunt: %v", err)
	}
	if res.Count != 2 {
		t.Errorf("expected 2 flights, got %d", res.Count)
	}
	if res.Flights[0].Price != 150 {
		t.Errorf("cheapest should rank first, got %.0f", res.Flights[0].Price)
	}
	// Origins should include rail-fly expansion since AMS is in home prefs.
	haveZWE := false
	for _, o := range res.Origins {
		if o == "ZWE" {
			haveZWE = true
		}
	}
	if !haveZWE {
		t.Errorf("rail-fly expansion missing from Origins: %v", res.Origins)
	}
	if len(progressSeen) < 3 {
		t.Errorf("expected progress callbacks, saw %v", progressSeen)
	}
}

func TestExpandOrigins_AffinityIncludedAtThreshold(t *testing.T) {
	prefs := mkPrefs()
	prefs.AirportAffinity = map[string]float64{"CDG": 3, "LIS": 2}

	out, err := ExpandOrigins("home", prefs)
	if err != nil {
		t.Fatalf("ExpandOrigins: %v", err)
	}
	got := map[string]bool{}
	for _, o := range out {
		got[o] = true
	}
	if !got["CDG"] {
		t.Errorf("CDG (affinity=3) should be included in home fan-out, got %v", out)
	}
	if got["LIS"] {
		t.Errorf("LIS (affinity=2) should NOT be included (below threshold), got %v", out)
	}
}

func TestExpandOrigins_AffinityNotAppliedToExplicitOrigin(t *testing.T) {
	prefs := mkPrefs()
	prefs.AirportAffinity = map[string]float64{"CDG": 10}

	// Explicit "HEL" — affinity fan-out must NOT apply.
	out, err := ExpandOrigins("HEL", prefs)
	if err != nil {
		t.Fatalf("ExpandOrigins: %v", err)
	}
	got := map[string]bool{}
	for _, o := range out {
		got[o] = true
	}
	if got["CDG"] {
		t.Errorf("CDG should not appear when origin is explicit 'HEL', got %v", out)
	}
}

func TestRouteSummary(t *testing.T) {
	f := models.FlightResult{Legs: []models.FlightLeg{
		{DepartureAirport: models.AirportInfo{Code: "BRU"}, ArrivalAirport: models.AirportInfo{Code: "AMS"}},
		{DepartureAirport: models.AirportInfo{Code: "AMS"}, ArrivalAirport: models.AirportInfo{Code: "PRG"}},
	}}
	if got := RouteSummary(f); got != "BRU→AMS→PRG" {
		t.Errorf("RouteSummary: %q", got)
	}
}

func TestAnnotations_RailFlyTagged(t *testing.T) {
	f := models.FlightResult{Legs: []models.FlightLeg{
		{DepartureAirport: models.AirportInfo{Code: "ZWE"}, ArrivalAirport: models.AirportInfo{Code: "PRG"}},
	}}
	if got := Annotations(f, []string{"AMS", "ZWE"}); got != "[rail+fly]" {
		t.Errorf("expected [rail+fly], got %q", got)
	}
}

func TestParseDuration(t *testing.T) {
	cases := []struct {
		in   string
		want int
	}{{"12h", 720}, {"90m", 90}, {"", 0}, {"garbage", 0}}
	for _, c := range cases {
		if got := ParseDuration(c.in); got != c.want {
			t.Errorf("ParseDuration(%q) = %d, want %d", c.in, got, c.want)
		}
	}
}

// An unpriced fare ranks after every priced one, so the top-N cut keeps the
// priced fares; the fares listed apart and their omission count reach the
// result (MIK-11533).
func TestMIK11533_SearchRanksPricedFaresFirstAndKeepsTheUnranked(t *testing.T) {
	search := func(context.Context, []string, []string, string, flights.SearchOptions) (*models.FlightSearchResult, error) {
		return &models.FlightSearchResult{Success: true, Count: 3,
			Flights:       []models.FlightResult{{Currency: "EUR"}, {Price: 100, Currency: "EUR"}, {Price: 90, Currency: "EUR"}},
			UnrankedFares: []models.FlightResult{{Price: 80, Currency: "USD"}}, UnrankedOmitted: 2,
		}, nil
	}
	res, err := Search(context.Background(), Request{Origin: "AMS", Destination: "PRG", Date: "2026-10-17", TopN: 2, PreferencesOverride: mkPrefs()}, search, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Flights) != 2 || res.Flights[0].Price != 90 || res.Flights[1].Price != 100 {
		t.Errorf("flights = %+v, want 90 then 100", res.Flights)
	}
	if len(res.UnrankedFares) != 1 || res.UnrankedOmitted != 2 {
		t.Errorf("unranked = %+v, omitted %d, want one fare and 2", res.UnrankedFares, res.UnrankedOmitted)
	}
}

// A partial search whose only fares were listed apart returns them, with the
// failed provider's status, instead of failing as incomplete.
func TestMIK11533_PartialSearchWithOnlyUnrankedFaresReturnsThem(t *testing.T) {
	search := func(context.Context, []string, []string, string, flights.SearchOptions) (*models.FlightSearchResult, error) {
		return &models.FlightSearchResult{Success: true,
			UnrankedFares: []models.FlightResult{{Price: 80, Currency: "USD"}}, UnrankedOmitted: 1,
			ProviderStatuses: []models.ProviderStatus{{ID: "kiwi", Status: models.StatusTimeout}},
		}, nil
	}
	res, err := Search(context.Background(), Request{Origin: "AMS", Destination: "PRG", Date: "2026-10-17", TopN: 2, PreferencesOverride: mkPrefs()}, search, nil)
	if err != nil {
		t.Fatalf("err = %v, want the listed-apart fares returned", err)
	}
	if len(res.UnrankedFares) != 1 || res.UnrankedOmitted != 1 || len(res.ProviderStatuses) != 1 {
		t.Errorf("result = %+v, want the fare, its omission count and the timeout status", res)
	}
}

// An outage of the lounge pages costs the traveller no flight.
func TestApplyFilters_KeepsFlightsItCannotCheck(t *testing.T) {
	old := hasLounge
	t.Cleanup(func() { hasLounge = old })
	hasLounge = func(ctx context.Context, _ string) (bool, error) {
		if _, limited := ctx.Deadline(); !limited {
			t.Error("the lounge check has no time limit")
		}
		return false, errors.New("HTTP 403")
	}
	flts := []models.FlightResult{{Legs: []models.FlightLeg{
		{DepartureAirport: models.AirportInfo{Code: "HEL"}},
		{DepartureAirport: models.AirportInfo{Code: "RIX"}, LayoverMinutes: 90},
	}}}
	out, log := ApplyFilters(context.Background(), flts, Request{LoungeRequired: true}, nil)
	if len(out) != 1 || log.LoungeAccess.Dropped != 0 || LoungeNote(log.LoungeAccess.Unchecked) != "Lounges could not be checked at RIX. No flight was left out because of that." {
		t.Errorf("kept %d, %+v", len(out), log.LoungeAccess)
	}
}
