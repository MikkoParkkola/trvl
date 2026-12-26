package flights

import (
	"context"
	"strings"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/batchexec"
	"github.com/MikkoParkkola/trvl/internal/models"
)

// MIK-11969: each direction has its own time windows, and Kiwi and Skiplagged
// are asked with them.

func TestSetTimeWindows(t *testing.T) {
	for text, want := range map[string]TimeWindow{
		"09:00-12:00": {After: "09:00", Before: "12:00"},
		"9:00 - ":     {After: "09:00"},
		"-18:30":      {Before: "18:30"},
		"00:00-":      {After: "00:00"},
		"":            {},
	} {
		o := SearchOptions{ReturnDate: "2027-03-20"}
		if err := o.SetTimeWindows(text, text, text, text); err != nil {
			t.Fatalf("%q: %v", text, err)
		}
		if o.departWindow() != want || o.Arrive != want || o.ReturnDepart != want || o.ReturnArrive != want {
			t.Errorf("%q read as %+v", text, o)
		}
	}
	for text, says := range map[string]string{
		"-": "write 09:00-12:00", "9-12": "write 09:00-12:00", "09:00": "write 09:00-12:00", "25:00-": "write 09:00-12:00",
		"22:00-02:00": "past midnight",
	} {
		if err := new(SearchOptions).SetTimeWindows("", text, "", ""); err == nil || !strings.Contains(err.Error(), says) || !strings.Contains(err.Error(), "arrive") {
			t.Errorf("%q: error %v, want one that says %q", text, err, says)
		}
	}
	if err := new(SearchOptions).SetTimeWindows("", "", "17:00-", ""); err == nil || !strings.Contains(err.Error(), "return date") {
		t.Errorf("a one-way search took a return window: %v", err)
	}
	older := SearchOptions{DepartAfter: "06:00"}
	if err := older.SetTimeWindows("", "", "", ""); err != nil || older.DepartAfter != "06:00" {
		t.Errorf("the older option was lost: %+v, %v", older, err)
	}
}

func windowTrip(times ...string) models.FlightResult {
	f := models.FlightResult{Price: 100, Currency: "EUR"}
	for i := 0; i < len(times); i += 2 {
		direction := "outbound"
		if i > 0 {
			direction = "inbound"
		}
		f.Legs = append(f.Legs, models.FlightLeg{Direction: direction, AirlineCode: "AY", DepartureTime: times[i], ArrivalTime: times[i+1]})
	}
	return f
}

func TestFitsTimeWindows(t *testing.T) {
	overnight := windowTrip("2027-03-16T22:00", "2027-03-17T08:00:00")
	round := windowTrip("2027-03-16T09:30", "2027-03-16T12:50", "2027-03-20T19:00", "2027-03-20T22:10")
	for name, c := range map[string]struct {
		trip models.FlightResult
		set  [4]string
		back bool
		want bool
	}{
		"an overnight trip lands in the morning": {overnight, [4]string{"", "07:00-09:00"}, false, true},
		"it does not land in the evening":        {overnight, [4]string{"", "18:00-"}, false, false},
		"the way out has its own windows":        {round, [4]string{"09:00-10:00", "-13:00"}, true, true},
		"the way back has its own":               {round, [4]string{"", "", "18:00-", "-22:30"}, true, true},
		"the way back leaves too late":           {round, [4]string{"", "", "-18:00"}, true, false},
		"the way back lands too late":            {round, [4]string{"", "", "", "-22:00"}, true, false},
		"a way back without times":               {overnight, [4]string{"", "", "18:00-"}, true, false},
		"no windows at all":                      {models.FlightResult{}, [4]string{}, true, true},
	} {
		opts := SearchOptions{}
		if c.back {
			opts.ReturnDate = "2027-03-20"
		}
		if err := opts.SetTimeWindows(c.set[0], c.set[1], c.set[2], c.set[3]); err != nil {
			t.Fatal(err)
		}
		if got := fitsTimeWindows(c.trip, opts); got != c.want {
			t.Errorf("%s: %v, want %v", name, got, c.want)
		}
	}
}

func TestKiwiAndSkiplaggedAreAskedWithTheFilters(t *testing.T) {
	opts := SearchOptions{DepartAfter: "09:30", DepartBefore: "12:10", Arrive: TimeWindow{Before: "23:30"}, MaxDuration: 90, Airlines: []string{"ay", "KL"}, MaxStops: models.OneStop}
	kiwi := buildKiwiSearchArgs("HEL", "BCN", "16/03/2027", "EUR", opts)
	for name, want := range map[string]any{
		"dtime_from": 9, "dtime_to": 13, "atime_from": nil, "atime_to": nil, // 23:30 rounds up to the day's end
		"max_fly_duration": 2, "select_airlines": "AY,KL", "max_sector_stopovers": 1,
	} {
		if kiwi[name] != want {
			t.Errorf("Kiwi %s = %v, want %v", name, kiwi[name], want)
		}
	}
	skip := buildSkiplaggedFlightSearchArgs("HEL", "BCN", "2027-03-16", opts)
	for name, want := range map[string]any{
		"departureTimeEarliest": 570, "departureTimeLatest": 730, "arrivalTimeEarliest": nil, "arrivalTimeLatest": 1410, "maxLayoverDuration": 90,
	} {
		if skip[name] != want {
			t.Errorf("Skiplagged %s = %v, want %v", name, skip[name], want)
		}
	}
	plain := buildKiwiSearchArgs("HEL", "BCN", "16/03/2027", "EUR", SearchOptions{})
	for name := range plain {
		if strings.Contains(name, "time") || strings.HasPrefix(name, "max_") || name == "select_airlines" {
			t.Errorf("a search without filters sends %s", name)
		}
	}
	if !kiwiEligibleOptions(opts) || !skiplaggedSearchEligible(batchexec.SharedClient(), opts) {
		t.Error("an airline filter still leaves a source out")
	}
}

func TestWayBackHasItsOwnWindows(t *testing.T) {
	opts := SearchOptions{ReturnDate: "2027-03-20"}
	if err := opts.SetTimeWindows("09:00-", "-13:00", "18:00-20:00", ""); err != nil {
		t.Fatal(err)
	}
	back := opts.wayBack()
	if back.departWindow() != (TimeWindow{"18:00", "20:00"}) || back.Arrive != (TimeWindow{}) {
		t.Errorf("way back searched with %+v", back)
	}
	if a, b := flightSearchKey("HEL", "BCN", "2027-03-16", opts), flightSearchKey("HEL", "BCN", "2027-03-16", back); a == b {
		t.Error("the windows are not part of the cache key")
	}
}

// A carrier searched on its own ignores the windows, so trvl holds both
// directions to them, each to its own.
func TestSingleCarrierSearchKeepsTheWindows(t *testing.T) {
	leg := func(from, to, depart, arrive string) models.FlightResult {
		return models.FlightResult{Price: 50, Currency: "EUR", Duration: 180, Legs: []models.FlightLeg{{
			DepartureAirport: models.AirportInfo{Code: from}, ArrivalAirport: models.AirportInfo{Code: to},
			DepartureTime: depart, ArrivalTime: arrive, Duration: 180, AirlineCode: "FR",
		}}}
	}
	search := func(_ context.Context, from, to, date, _ string, _ SearchOptions) ([]models.FlightResult, error) {
		return []models.FlightResult{
			leg(from, to, date+"T06:00", date+"T09:00"),
			leg(from, to, date+"T10:00", date+"T13:00"),
			leg(from, to, date+"T18:00", date+"T21:00"),
		}, nil
	}
	opts := SearchOptions{ReturnDate: "2026-07-08"}
	if err := opts.SetTimeWindows("09:00-12:00", "", "17:00-", ""); err != nil {
		t.Fatal(err)
	}
	res, err := searchSingleLCC(context.Background(), "Ryanair", search, "STN", "DUB", "2026-07-01", opts)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Flights) != 1 {
		t.Fatalf("got %d trips, want the one that fits", len(res.Flights))
	}
	legs := res.Flights[0].Legs
	if legs[0].DepartureTime != "2026-07-01T10:00" || legs[1].DepartureTime != "2026-07-08T18:00" {
		t.Errorf("wrong trip: %+v", legs)
	}

	opts = SearchOptions{MaxDuration: 170}
	if res, err = searchSingleLCC(context.Background(), "Ryanair", search, "STN", "DUB", "2026-07-01", opts); err != nil || len(res.Flights) != 0 {
		t.Errorf("a trip over the limit was kept: %v", err)
	}
}

// A source asked by name is held to the filters it did not apply itself.
func TestNamedProviderIsHeldToTheFilters(t *testing.T) {
	saved := soloSearch
	defer func() { soloSearch = saved }()
	soloSearch = func(context.Context, string, string, string, string, SearchOptions) (*models.FlightSearchResult, error) {
		var rows []models.FlightResult
		for _, r := range []struct{ code, depart, arrive string }{
			{"AY", "T06:00", "T10:00"}, {"FR", "T10:00", "T14:00"}, {"AY", "T10:05", "T14:05"},
		} {
			rows = append(rows, models.FlightResult{Price: 90, Currency: "EUR", Duration: 240, Legs: []models.FlightLeg{
				plausLeg(r.code, "HEL", "BCN", "2027-03-16"+r.depart, "2027-03-16"+r.arrive, 240),
			}})
			rows[len(rows)-1].Legs[0].AirlineCode = r.code
		}
		return &models.FlightSearchResult{Success: true, Flights: rows, ProviderStatuses: []models.ProviderStatus{{ID: "skiplagged", Status: "ok", Results: len(rows)}}}, nil
	}
	opts := SearchOptions{Airlines: []string{"AY"}, Currency: "EUR"}
	if err := opts.SetTimeWindows("09:00-12:00", "", "", ""); err != nil {
		t.Fatal(err)
	}
	res, err := SearchProviders(context.Background(), []string{"skiplagged"}, "HEL", "BCN", "2027-03-16", opts)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Flights) != 1 || res.Flights[0].Legs[0].DepartureTime != "2027-03-16T10:05" {
		t.Errorf("got %+v, want only the Finnair flight at 10:05", res.Flights)
	}
	if len(res.ProviderStatuses) != 1 || res.ProviderStatuses[0].Results != 1 {
		t.Errorf("status %+v counts flights that were filtered out", res.ProviderStatuses)
	}
}

// Skiplagged names a journey's airlines in words and its flights in the id. An
// airline filter and a duration limit read each direction from there.
func TestSkiplaggedRowsMeetAirlineAndDurationFilters(t *testing.T) {
	rows, err := parseSkiplaggedFlights([]byte(`{"flights":[{
		"id":"HEL-BCN-2027-03-16-2027-03-20-trip=SK709-FR3077,FR6944-AY826","airlines":"Finnair, Ryanair, Scandinavian Airlines",
		"duration":"6h 0m","layovers":1,"price":{"amount":140,"currency":"EUR"},
		"departure":{"airport":"HEL","dateTime":"2027-03-16T09:00:00+02:00"},"arrival":{"airport":"BCN","dateTime":"2027-03-16T14:00:00+01:00"},
		"returnFlight":{"duration":"7h 0m","layovers":1,
			"departure":{"airport":"BCN","dateTime":"2027-03-20T10:00:00+01:00"},"arrival":{"airport":"HEL","dateTime":"2027-03-20T18:00:00+02:00"}}}]}`))
	if err != nil || len(rows) != 1 {
		t.Fatalf("rows %v, err %v", rows, err)
	}
	for _, c := range []struct {
		name string
		opts SearchOptions
		want int
	}{
		{"airline of the way back", SearchOptions{Airlines: []string{"ay"}}, 1},
		{"airline of the way out", SearchOptions{Airlines: []string{"SK"}}, 1},
		{"airline not on the trip", SearchOptions{Airlines: []string{"KL"}}, 0},
		{"both ways within the limit", SearchOptions{MaxDuration: 420}, 1},
		{"way back over the limit", SearchOptions{MaxDuration: 400}, 0},
	} {
		if got := len(filterFlightResults(rows, c.opts)); got != c.want {
			t.Errorf("%s: kept %d, want %d", c.name, got, c.want)
		}
	}
}
