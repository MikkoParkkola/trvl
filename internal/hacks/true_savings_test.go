package hacks

import (
	"context"
	"math"
	"regexp"
	"strings"
	"sync"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/flights"
	"github.com/MikkoParkkola/trvl/internal/ground"
	"github.com/MikkoParkkola/trvl/internal/models"
)

const (
	tsOut = "2027-05-07" // a Friday, so tuesday_booking runs
	tsRet = "2027-05-14"
)

// fakeMarket answers every flight and ground search from two maps and records
// the options each flight search carried. Anything not listed has no fare.
type fakeMarket struct {
	flights map[string][]models.FlightResult // "HEL>CDG|date|return"
	ground  map[string][]models.GroundRoute  // "Helsinki>Paris|date"
	mu      sync.Mutex
	asked   []flights.SearchOptions
}

func (m *fakeMarket) input(from, to, ret string, naive float64) DetectorInput {
	return DetectorInput{
		Origin: from, Destination: to, Date: tsOut, ReturnDate: ret, Currency: "EUR", NaivePrice: naive,
		SearchOverride: func(_ context.Context, o, d, date string, opts flights.SearchOptions) (*models.FlightSearchResult, error) {
			m.mu.Lock()
			m.asked = append(m.asked, opts)
			m.mu.Unlock()
			found := m.flights[o+">"+d+"|"+date+"|"+opts.ReturnDate]
			return &models.FlightSearchResult{Success: len(found) > 0, Flights: found, Count: len(found)}, nil
		},
		NearbyDays: func(context.Context) (found []models.FlightResult) {
			for delta := -3; delta <= 3; delta++ {
				found = append(found, m.flights[from+">"+to+"|"+addDays(tsOut, delta)+"|"+adjustReturnDate(ret, delta)]...)
			}
			return found
		},
		GroundSearchOverride: func(_ context.Context, a, b, date string, _ ground.SearchOptions) (*models.GroundSearchResult, error) {
			found := m.ground[a+">"+b+"|"+date]
			return &models.GroundSearchResult{Success: len(found) > 0, Routes: found, Count: len(found)}, nil
		},
	}
}

// fly is one priced flight through the given airports, leaving at dep and
// landing at arr (its only stop is at noon).
func fly(price float64, dep, arr string, airports ...string) []models.FlightResult {
	f := models.FlightResult{Price: price, Currency: "EUR"}
	for i := 0; i+1 < len(airports); i++ {
		leg := models.FlightLeg{
			DepartureAirport: models.AirportInfo{Code: airports[i]}, ArrivalAirport: models.AirportInfo{Code: airports[i+1]},
			DepartureTime: dep, ArrivalTime: arr, AirlineCode: "AY", Airline: "Finnair",
		}
		if i > 0 {
			leg.DepartureTime = dep[:11] + "12:30"
		}
		if i+2 < len(airports) {
			leg.ArrivalTime = dep[:11] + "12:00"
		}
		f.Legs = append(f.Legs, leg)
	}
	return []models.FlightResult{f}
}

func ride(price float64, dep, arr string) []models.GroundRoute {
	return []models.GroundRoute{{
		Provider: "carrier", Type: "bus", Price: price, Currency: "EUR", PriceProvenance: models.PriceLive,
		Departure: models.GroundStop{City: "A", Time: dep}, Arrival: models.GroundStop{City: "B", Time: arr},
	}}
}

// detectType runs the whole roster and keeps the hacks of one type.
func detectType(t *testing.T, in DetectorInput, typ string) []Hack {
	t.Helper()
	hs, _ := DetectAll(context.Background(), in)
	return ofType(hs, typ)
}

func ofType(hs []Hack, typ string) []Hack {
	var out []Hack
	for _, h := range hs {
		if h.Type == typ {
			out = append(out, h)
		}
	}
	return out
}

// offer is the price of the first hack: 0 for none, -1 for one without a price.
func offer(hs []Hack) float64 {
	if len(hs) == 0 {
		return 0
	}
	if hs[0].Price == 0 {
		return -1
	}
	return hs[0].Price
}

func useRoster(t *testing.T, fn detectFn) {
	t.Helper()
	prev := currentDetectorRoster()
	setDetectorRoster(func() []detectFn { return []detectFn{fn} })
	t.Cleanup(func() { setDetectorRoster(prev) })
}

// 1. Old behaviour caught: the detector's own difference was subtracted from
// the user's fare, so a 140 trip was announced as 90 to a user who saw 100.
func TestTrueSavings_FalseHeadline(t *testing.T) {
	m := &fakeMarket{}
	bad := []Hack{
		{Type: "dearer", Price: 140, Savings: 10, Currency: "EUR"},
		{Type: "nan", Price: math.NaN(), Savings: 10, Currency: "EUR"},
		{Type: "inf", Price: math.Inf(1), Savings: 10, Currency: "EUR"},
		{Type: "negative", Price: -5, Savings: 10, Currency: "EUR"},
		{Type: "zero", Price: 0, Savings: 10, Currency: "EUR"},
		{Type: "foreign", Price: 50, Savings: 10, Currency: "SEK"},
	}
	for _, h := range bad {
		fn := func(context.Context, DetectorInput) []Hack { return []Hack{h} }
		in := m.input("HEL", "CDG", "", 100)
		if s := BestSaving(context.Background(), in, fn); s != nil {
			t.Errorf("%s: BestSaving = %+v, want none", h.Type, s)
		}
		useRoster(t, fn)
		all, _ := DetectAll(context.Background(), in)
		for _, got := range all {
			if got.Savings != 0 || got.Type != "zero" {
				t.Errorf("%s: DetectAll shows %+v", h.Type, got)
			}
		}
	}
	good := func(context.Context, DetectorInput) []Hack {
		return []Hack{{Type: "a", Price: 80, Savings: 70, Currency: "EUR"}, {Type: "b", Price: 60, Savings: 1, Currency: "EUR"}}
	}
	s := BestSaving(context.Background(), m.input("HEL", "CDG", "", 100), good)
	if s == nil || s.Type != "b" || s.Price != 60 || s.Savings != 40 {
		t.Errorf("BestSaving = %+v, want b at 60 saving 40", s)
	}
	for _, naive := range []float64{math.NaN(), math.Inf(1), -1} {
		if s := BestSaving(context.Background(), m.input("HEL", "CDG", "", naive), good); s != nil {
			t.Errorf("baseline %v: got %+v", naive, s)
		}
	}
}

// 1b. Old behaviour caught: without a caller's baseline every detector used its
// own; now DetectAll searches one, for the user's trip.
func TestTrueSavings_BaselineIsSearchedOnce(t *testing.T) {
	m := &fakeMarket{flights: map[string][]models.FlightResult{
		"HEL>CDG|" + tsOut + "|" + tsRet: fly(300, tsOut+"T08:00", tsOut+"T11:00", "HEL", "CDG"),
	}}
	useRoster(t, func(context.Context, DetectorInput) []Hack {
		return []Hack{{Type: "x", Price: 250, Currency: "EUR"}}
	})
	hs, _ := DetectAll(context.Background(), m.input("HEL", "CDG", tsRet, 0))
	if len(m.asked) != 1 || len(hs) != 1 || hs[0].Savings != 50 {
		t.Fatalf("searches %d, hacks %+v; want one search and 50 saved", len(m.asked), hs)
	}
}

// 2 and 5b. Old behaviour caught: routesThroughDestination accepted any flight
// and the price was the cheapest of all flights, bags or not.
func TestTrueSavings_HiddenCity(t *testing.T) {
	dep, arr := tsOut+"T08:00", tsOut+"T15:00"
	direct := fly(60, dep, arr, "HEL", "ARN")
	via := fly(90, dep, arr, "HEL", "AMS", "ARN")
	for _, c := range []struct {
		name  string
		found []models.FlightResult
		bags  int
		want  float64
	}{
		{"does not pass the city", direct, 0, 0},
		{"no legs", []models.FlightResult{{Price: 50, Currency: "EUR"}}, 0, 0},
		{"price of the passing flight", append(append([]models.FlightResult{}, direct...), via...), 0, 90},
		{"checked bag", via, 1, 0},
	} {
		m := &fakeMarket{flights: map[string][]models.FlightResult{"HEL>ARN|" + tsOut + "|": c.found}}
		in := m.input("HEL", "AMS", "", 200)
		in.Search.CheckedBags = c.bags
		if got := offer(detectType(t, in, "hidden_city")); got != c.want {
			t.Errorf("%s: price %v, want %v", c.name, got, c.want)
		}
	}
}

// 3. Old behaviour caught: the flight after a ferry was searched on the day the
// ferry leaves, and no buffer was checked.
func TestTrueSavings_FerryConnection(t *testing.T) {
	const next = "2027-05-08"
	for _, c := range []struct {
		name, day, dep string
		want           float64
	}{
		{"flight on the ferry's day", tsOut, "T20:00", 0},
		{"next day, 4 h after arrival", next, "T15:00", 145},
		{"next day, 1 h after arrival", next, "T12:00", 0},
		{"no departure time", next, "", 0},
	} {
		m := &fakeMarket{
			flights: map[string][]models.FlightResult{"RIX>CDG|" + c.day + "|": fly(100, c.day+c.dep, c.day+"T23:00", "RIX", "CDG")},
			ground:  map[string][]models.GroundRoute{"Helsinki>Riga|" + tsOut: ride(45, tsOut+"T17:00", next+"T11:00")},
		}
		for _, typ := range []string{"ferry_positioning", "multimodal_positioning"} {
			if got := offer(detectType(t, m.input("HEL", "CDG", "", 400), typ)); got != c.want {
				t.Errorf("%s, %s: price %v, want %v", typ, c.name, got, c.want)
			}
		}
	}
}

// A ferry that lands at 22:00 meets a flight after 01:00 the next day.
func TestTrueSavings_ConnectionAcrossMidnight(t *testing.T) {
	const next = "2027-05-08"
	m := &fakeMarket{
		flights: map[string][]models.FlightResult{"RIX>CDG|" + next + "|": fly(100, next+"T02:00", next+"T05:00", "RIX", "CDG")},
		ground:  map[string][]models.GroundRoute{"Helsinki>Riga|" + tsOut: ride(45, tsOut+"T08:00", tsOut+"T22:00")},
	}
	for _, typ := range []string{"ferry_positioning", "multimodal_positioning"} {
		if got := offer(detectType(t, m.input("HEL", "CDG", "", 400), typ)); got != 145 {
			t.Errorf("%s: price %v, want 145", typ, got)
		}
	}
}

var claimedAmount = regexp.MustCompile(`(?i)(sav\w*|cheaper|discount)[^.]{0,25}\d|\d+ ?%`)

// 4 and 7. Old behaviour caught: percentages, typical fares, tax tables and
// hotel averages were reported as money saved.
func TestTrueSavings_EstimatesAreTips(t *testing.T) {
	sas := fly(100, tsOut+"T08:00", tsOut+"T10:00", "HEL", "CPH")
	sas[0].Legs[0].AirlineCode, sas[0].Legs[0].Airline = "SK", "SAS"
	m := &fakeMarket{flights: map[string][]models.FlightResult{"HEL>CPH|" + tsOut + "|": sas},
		ground: map[string][]models.GroundRoute{"Helsinki>Copenhagen|" + tsOut: ride(40, tsOut+"T21:00", "2027-05-08T08:00")}}
	group := m.input("HEL", "CPH", "", 900)
	group.Passengers = 3
	for typ, in := range map[string]DetectorInput{
		"currency_arbitrage": m.input("HEL", "CPH", "", 100),
		"night_transport":    m.input("HEL", "CPH", "", 100),
		"error_fare":         m.input("HEL", "JFK", "", 20),
		"flash_sale":         m.input("HEL", "JFK", "", 140),
		"group_split":        group,
		"departure_tax":      m.input("CPH", "JFK", "", 700),
		"ferry_cabin_hotel":  m.input("HEL", "ARN", "", 100),
	} {
		hs := append(detectType(t, in, typ), ofType(DetectFlightTips(context.Background(), in), typ)...)
		if len(hs) == 0 && typ != "departure_tax" {
			t.Errorf("%s: no tip", typ)
		}
		for _, h := range hs {
			if h.Savings != 0 || h.Price != 0 {
				t.Errorf("%s: price %v, savings %v; want a tip", typ, h.Price, h.Savings)
			}
			if typ == "error_fare" || typ == "flash_sale" {
				continue // how far a shown fare lies below the usual one is not a saving claim
			}
			if s := claimedAmount.FindString(strings.Join(append(h.Steps, h.Title, h.Description), ". ")); s != "" {
				t.Errorf("%s: text claims an amount: %q", typ, s)
			}
		}
	}
	for _, h := range DetectFuelSurcharge("LHR", "JFK", []string{"BA", "LH"}) {
		if h.Savings != 0 || strings.Contains(h.Title, "save") {
			t.Errorf("fuel_surcharge: %q savings %v", h.Title, h.Savings)
		}
	}
}

// 6. Old behaviour caught: detector searches asked for 1 adult in economy with
// no bags, whatever the user asked for.
func TestTrueSavings_SearchesCarryTheUsersOptions(t *testing.T) {
	for _, ret := range []string{"", tsRet} {
		for _, route := range [][2]string{{"HEL", "CDG"}, {"AMS", "HEL"}, {"HEL", "AMS"}, {"HEL", "SPU"}} {
			m := &fakeMarket{}
			in := m.input(route[0], route[1], ret, 500)
			in.Search = flights.SearchOptions{Adults: 2, CheckedBags: 1, CabinClass: models.Business, Airlines: []string{"AY"}}
			_, _ = DetectAll(context.Background(), in)
			if len(m.asked) < 2 {
				t.Errorf("%v: only %d searches seen", route, len(m.asked))
			}
			for _, o := range m.asked {
				if o.Adults != 2 || o.CheckedBags != 1 || o.CabinClass != models.Business || len(o.Airlines) != 1 || o.Currency != "EUR" {
					t.Errorf("%v: search with adults %d, bags %d, cabin %v, airlines %v, %q", route, o.Adults, o.CheckedBags, o.CabinClass, o.Airlines, o.Currency)
					break
				}
			}
		}
	}
}

// 8. Old behaviour caught: London departures got an EU delay-compensation tip.
func TestTrueSavings_LondonHasNoEUDelayTip(t *testing.T) {
	m := &fakeMarket{}
	for _, from := range []string{"LHR", "LGW", "STN"} {
		if hs := detectEU261(context.Background(), m.input(from, "HEL", "", 100)); len(hs) != 0 {
			t.Errorf("%s: %+v", from, hs)
		}
	}
}
