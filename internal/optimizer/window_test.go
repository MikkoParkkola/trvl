package optimizer

import (
	"cmp"
	"context"
	"errors"
	"math"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/baggage"
	"github.com/MikkoParkkola/trvl/internal/batchexec"
	"github.com/MikkoParkkola/trvl/internal/flights"
	"github.com/MikkoParkkola/trvl/internal/models"
)

type wideAsk struct {
	origins, dests []string
	depart, ret    string
	flex           int
	opts           flights.SearchOptions
}

// stubWindow answers the wide search and returns what was asked.
func stubWindow(t *testing.T, answer func(wideAsk) ([]models.FlightResult, error)) *[]wideAsk {
	t.Helper()
	saved := searchAnyDates
	t.Cleanup(func() { searchAnyDates = saved })
	var mu sync.Mutex
	asked := &[]wideAsk{}
	searchAnyDates = func(_ context.Context, origins, dests []string, depart, ret string, flex int, opts flights.SearchOptions) ([]models.FlightResult, error) {
		mu.Lock()
		defer mu.Unlock()
		a := wideAsk{origins, dests, depart, ret, flex, opts}
		*asked = append(*asked, a)
		return answer(a)
	}
	return asked
}

func noWindow(t *testing.T) {
	stubWindow(t, func(wideAsk) ([]models.FlightResult, error) { return nil, nil })
}

// fare is a nonstop each way; an empty back is one way.
func fare(price float64, from, to, out, backFrom, backTo, back string) models.FlightResult {
	leg := func(way, from, to, day string) models.FlightLeg {
		l := models.FlightLeg{Direction: way, Airline: "Finnair", AirlineCode: "AY", DepartureTime: day + "T10:00", ArrivalTime: day + "T13:00"}
		l.DepartureAirport.Code, l.ArrivalAirport.Code = from, to
		return l
	}
	f := models.FlightResult{Price: price, Currency: "EUR", Legs: []models.FlightLeg{leg("outbound", from, to, out)}}
	if back != "" {
		f.Legs = append(f.Legs, leg("inbound", backFrom, backTo, back))
	}
	return f
}

// optimizeWith runs the whole search offline: every single search finds the
// asked trip at 200 and nothing else, unless single says otherwise.
func optimizeWith(t *testing.T, in OptimizeInput, single func(from, to, out, back string) []models.FlightResult) (*OptimizeResult, *[]string) {
	t.Helper()
	savedSearch, savedCalendar, savedRate := candidateSearch, searchCalendar, convertCurrency
	t.Cleanup(func() { candidateSearch, searchCalendar, convertCurrency = savedSearch, savedCalendar, savedRate })
	convertCurrency = func(_ context.Context, amount float64, _, to string) (float64, string) { return amount, to }
	searchCalendar = func(context.Context, string, string, flights.CalendarOptions) (*models.DateSearchResult, error) {
		return &models.DateSearchResult{Success: true}, nil
	}
	var mu sync.Mutex
	searched := &[]string{}
	candidateSearch = func(_ context.Context, _ *batchexec.Client, from, to, out string, o flights.SearchOptions) (*models.FlightSearchResult, error) {
		mu.Lock()
		*searched = append(*searched, strings.Join([]string{from, to, out, o.ReturnDate}, " "))
		mu.Unlock()
		if single != nil {
			if f := single(from, to, out, o.ReturnDate); f != nil {
				return &models.FlightSearchResult{Success: true, Flights: f}, nil
			}
		}
		if from == in.Origin && to == in.Destination && out == in.DepartDate {
			return &models.FlightSearchResult{Success: true, Flights: []models.FlightResult{fare(200, from, to, out, to, from, o.ReturnDate)}}, nil
		}
		return &models.FlightSearchResult{}, nil
	}
	in.Currency, in.CarryOnOnly = "EUR", true
	got, err := Optimize(t.Context(), in)
	if err != nil {
		t.Fatal(err)
	}
	return got, searched
}

func asked() OptimizeInput {
	return OptimizeInput{Origin: "HEL", Destination: "BCN", DepartDate: "2027-03-10", ReturnDate: "2027-03-17", MaxResults: 9}
}

func TestWindow_ReturnDateMovesAlone(t *testing.T) {
	stubWindow(t, func(a wideAsk) ([]models.FlightResult, error) {
		return []models.FlightResult{fare(140, "HEL", "BCN", "2027-03-09", "BCN", "HEL", "2027-03-20")}, nil
	})
	got, _ := optimizeWith(t, asked(), nil)
	best := got.Options[0]
	if best.AllInCost != 140 || best.SavingsVsBaseline != 60 || !strings.Contains(best.Strategy, "2027-03-09 to 2027-03-20") {
		t.Fatalf("first option %+v, want 140 for 9 to 20 March", best)
	}
	if n := len(best.Legs); n != 2 || best.Legs[1].Date != "2027-03-20" || best.Legs[1].Price != 0 || best.Legs[1].Notes == "" {
		t.Errorf("legs %+v, want the way back on the 20th, marked as in the fare", best.Legs)
	}
}

func TestWindow_TwoRequests(t *testing.T) {
	none := func(wideAsk) ([]models.FlightResult, error) { return nil, nil }
	in := asked()
	in.Guests = 3
	got := stubWindow(t, none)
	optimizeWith(t, in, nil)
	slices.SortFunc(*got, func(a, b wideAsk) int { return cmp.Compare(len(a.origins), len(b.origins)) })
	if len(*got) != 2 {
		t.Fatalf("asked %+v, want two requests", *got)
	}
	home, near := (*got)[0], (*got)[1]
	if !slices.Equal(home.origins, []string{"HEL"}) || !slices.Equal(home.dests, []string{"BCN"}) {
		t.Errorf("home request %+v", home)
	}
	if !slices.Contains(near.origins, "TLL") || !slices.Contains(near.origins, "HEL") || !slices.Contains(near.dests, "GRO") {
		t.Errorf("near request %+v", near)
	}
	for _, a := range *got {
		if a.opts.Adults != 3 || a.opts.Currency != "EUR" || a.flex != 3 || a.ret != in.ReturnDate || a.depart != in.DepartDate {
			t.Errorf("request %+v does not carry the question", a)
		}
	}

	in.ReturnDate = ""
	got = stubWindow(t, none)
	optimizeWith(t, in, nil)
	if len(*got) != 1 || len((*got)[0].origins) < 2 {
		t.Errorf("one way asked %+v, want the nearby airports only", *got)
	}

	in.MaxAPICalls = 8 // the asked trip and seven days: no room for the wide request
	got = stubWindow(t, none)
	optimizeWith(t, in, nil)
	if len(*got) != 0 {
		t.Errorf("small budget still asked %+v", *got)
	}
}

// Getting to a nearby airport is paid on every end it is used at, and each
// option's legs add up to its transfer cost.
func TestWindow_TransfersPerEnd(t *testing.T) {
	stubWindow(t, func(wideAsk) ([]models.FlightResult, error) {
		return []models.FlightResult{
			fare(50, "TLL", "BCN", "2027-03-10", "BCN", "TLL", "2027-03-18"),
			fare(51, "TLL", "BCN", "2027-03-10", "BCN", "HEL", "2027-03-18"),
			fare(52, "HEL", "GRO", "2027-03-10", "GRO", "HEL", "2027-03-18"),
			fare(53, "HEL", "GRO", "2027-03-10", "BCN", "HEL", "2027-03-18"),
		}, nil
	})
	in := asked()
	in.Guests = 2
	got, _ := optimizeWith(t, in, nil)
	want := map[float64]float64{50: 120, 51: 60, 52: 48, 53: 24} // Tallinn 30, Girona 12 each way, for two
	for _, o := range got.Options {
		transfer, ok := want[o.BaseCost]
		if !ok {
			continue
		}
		delete(want, o.BaseCost)
		sum, flown := 0.0, 0
		at := ""
		for _, l := range o.Legs {
			if at != "" && l.From != at {
				t.Errorf("%s: a leg starts at %s, the one before ended at %s: %+v", o.Strategy, l.From, at, o.Legs)
			}
			at = l.To
			if l.Type == "ground" {
				sum += l.Price
			} else {
				flown++
			}
		}
		if o.TransferCost != transfer || math.Abs(sum-transfer) > 0.01 || o.AllInCost != o.BaseCost+transfer || flown != 2 {
			t.Errorf("%s: transfers %v (legs %v), all in %v, flights %d; want transfers %v", o.Strategy, o.TransferCost, sum, o.AllInCost, flown, transfer)
		}
	}
	if len(want) > 0 {
		t.Errorf("no option for the fares %v", want)
	}
}

// The same rule holds for the airports searched one by one, and for trains.
func TestTransfersAndTrainsPayBothWays(t *testing.T) {
	noWindow(t)
	single := func(from, to, out, back string) []models.FlightResult {
		if from == "TLL" {
			return []models.FlightResult{fare(50, from, to, out, to, from, back)}
		}
		return nil
	}
	in := asked()
	in.MaxAPICalls = 30
	for back, want := range map[string]float64{in.ReturnDate: 110, "": 80} {
		in.ReturnDate = back
		got, _ := optimizeWith(t, in, single)
		if o := got.Options[0]; o.AllInCost != want {
			t.Errorf("return %q: %+v, want %v all in", back, o, want)
		}
	}
	train := func(back string) float64 {
		for _, c := range expandCandidates(OptimizeInput{Origin: "MAD", Destination: "BCN", DepartDate: "2027-03-10", ReturnDate: back}) {
			if slices.Contains(c.hackTypes, "rail_competition") {
				return c.baseCost
			}
		}
		t.Fatal("no train for Madrid to Barcelona")
		return 0
	}
	if one, both := train(""), train("2027-03-17"); both != 2*one {
		t.Errorf("a train there and back costs %v, one way %v", both, one)
	}
}

// Trips nobody asked for, or nobody can take, are never offered.
func TestWindow_RefusesWrongTrips(t *testing.T) {
	good := func() models.FlightResult { return fare(20, "HEL", "BCN", "2027-03-10", "BCN", "HEL", "2027-03-18") }
	noTime := good()
	noTime.Legs[0].DepartureTime = ""
	noEnd := good()
	noEnd.Legs[0].DepartureAirport.Code = ""
	for name, f := range map[string]models.FlightResult{
		"leaves too early":  fare(20, "HEL", "BCN", "2027-03-06", "BCN", "HEL", "2027-03-18"),
		"leaves too late":   fare(20, "HEL", "BCN", "2027-03-14", "BCN", "HEL", "2027-03-18"),
		"returns too early": fare(20, "HEL", "BCN", "2027-03-10", "BCN", "HEL", "2027-03-13"),
		"returns too late":  fare(20, "HEL", "BCN", "2027-03-10", "BCN", "HEL", "2027-03-21"),
		"from elsewhere":    fare(20, "OSL", "BCN", "2027-03-10", "BCN", "HEL", "2027-03-18"),
		"to elsewhere":      fare(20, "HEL", "MAD", "2027-03-10", "BCN", "HEL", "2027-03-18"),
		"never comes home":  fare(20, "HEL", "BCN", "2027-03-10", "BCN", "OSL", "2027-03-18"),
		"no way back":       fare(20, "HEL", "BCN", "2027-03-10", "", "", ""),
		"no departure time": noTime,
		"no airport":        noEnd,
	} {
		stubWindow(t, func(wideAsk) ([]models.FlightResult, error) { return []models.FlightResult{f}, nil })
		got, _ := optimizeWith(t, asked(), nil)
		if got.Options[0].AllInCost != 200 {
			t.Errorf("%s: offered %+v", name, got.Options[0])
		}
	}
	stubWindow(t, func(wideAsk) ([]models.FlightResult, error) { return []models.FlightResult{good()}, nil })
	if got, _ := optimizeWith(t, asked(), nil); got.Options[0].AllInCost != 20 {
		t.Errorf("the good trip was refused too: %+v", got.Options[0])
	}
}

func TestWindow_RefusalKeepsTheOtherSearches(t *testing.T) {
	stubWindow(t, func(wideAsk) ([]models.FlightResult, error) { return nil, errors.New("kiwi said no") })
	got, searched := optimizeWith(t, asked(), nil)
	if got.Options[0].AllInCost != 200 || strings.Count(got.Note, "kiwi said no") != 1 {
		t.Errorf("options %+v, note %q", got.Options, got.Note)
	}
	if !slices.Contains(*searched, "HEL BCN 2027-03-09 2027-03-16") {
		t.Errorf("the flex days were not searched one by one: %v", *searched)
	}
}

// Only the requests that are sent come off the budget, and a failure of either
// one is named.
func TestWindow_BudgetAndEitherFailure(t *testing.T) {
	in := asked()
	in.MaxAPICalls = 9 // one wide request, seven days and the asked trip
	in.ReturnDate = ""
	got := stubWindow(t, func(wideAsk) ([]models.FlightResult, error) { return nil, nil })
	optimizeWith(t, in, nil)
	if len(*got) != 1 {
		t.Errorf("asked %+v, want the one that fits exactly", *got)
	}

	stubWindow(t, func(a wideAsk) ([]models.FlightResult, error) {
		if len(a.origins) > 1 {
			return nil, errors.New("nearby refused")
		}
		return nil, nil
	})
	if res, _ := optimizeWith(t, asked(), nil); !strings.Contains(res.Note, "nearby refused") {
		t.Errorf("note %q hides the failed nearby search", res.Note)
	}
}

func TestDearerBagAirline(t *testing.T) {
	fare := func(out, back string) models.FlightResult {
		return models.FlightResult{Price: 100, Currency: "EUR", Legs: []models.FlightLeg{
			{AirlineCode: out}, {AirlineCode: back, Direction: "inbound"}}}
	}
	for _, c := range [][3]string{{"BA", "FR", "FR"}, {"FR", "BA", "FR"}, {"BA", "ZZ", "ZZ"}, {"ZZ", "BA", "ZZ"}, {"BA", "", "BA"}, {"BA", "BA", "BA"}} {
		if got := dearerBagAirline(fare(c[0], c[1]), false, true, nil); got != c[2] {
			t.Errorf("out %s back %s: bags priced by %s, want %s", c[0], c[1], got, c[2])
		}
	}
}

// Separate tickets count every airline, and a card that frees the bag on one does
// not free it on the other.
func TestDearerBagAirline_TicketsAndCards(t *testing.T) {
	f := models.FlightResult{Price: 100, SelfConnect: true, Legs: []models.FlightLeg{{AirlineCode: "BA"}, {AirlineCode: "FR"}}}
	if got := dearerBagAirline(f, false, true, nil); got != "FR" {
		t.Errorf("separate tickets priced by %s, want FR", got)
	}
	f.SelfConnect = false
	if got := dearerBagAirline(f, false, true, nil); got != "BA" {
		t.Errorf("one ticket priced by %s, want BA", got)
	}
	f.Legs = []models.FlightLeg{{AirlineCode: "AY"}, {AirlineCode: "FR", Direction: "inbound"}}
	if got := dearerBagAirline(f, false, true, []baggage.FFStatus{{Alliance: "oneworld", Tier: "sapphire"}}); got != "FR" {
		t.Errorf("with a card for AY priced by %s, want FR", got)
	}
}

func TestOneWay(t *testing.T) {
	f := models.FlightResult{Duration: 360, Legs: []models.FlightLeg{
		{Airline: "Finnair", AirlineCode: "AY", Duration: 100}, {AirlineCode: "IB", Duration: 60, LayoverMinutes: 30},
		{AirlineCode: "FR", Duration: 170, LayoverMinutes: 9000, Direction: "inbound"}}}
	if a, m := oneWay(f, false); a != "Finnair" || m != 190 {
		t.Errorf("out %s %d, want Finnair 190", a, m)
	}
	if a, m := oneWay(f, true); a != "FR" || m != 170 {
		t.Errorf("back %s %d, want FR 170", a, m)
	}
	f.Legs[1].Duration = 0
	if _, m := oneWay(f, false); m != 0 {
		t.Errorf("out takes %d, want unknown", m)
	}
}

// Fares are compared only in one currency, and the legs add up to the total.
func TestTakeWindowFares_OneCurrency(t *testing.T) {
	c := &candidate{currency: "USD", flights: []models.FlightResult{{Price: 100, Currency: "USD"}}, window: []models.FlightResult{{Price: 90, Currency: "EUR"}}}
	takeWindowFares([]*candidate{c}, "EUR")
	if len(c.flights) != 1 {
		t.Errorf("fares %+v mix currencies", c.flights)
	}
	o := candidateToOption(&candidate{origin: "STN", dest: "ATH", departDate: "2027-03-10", returnDate: "2027-03-17", ground: [4]float64{15, 0, 0, 15}, transferCost: 70.68, currency: "USD"}, 1, OptimizeInput{Origin: "LHR", Destination: "ATH"})
	sum := 0.0
	for _, l := range o.Legs {
		sum += l.Price
	}
	if sum != o.TransferCost {
		t.Errorf("transfer legs add up to %v, total says %v", sum, o.TransferCost)
	}
}

// A transfer after a night flight is on the day it lands.
func TestTransferIsOnTheLandingDay(t *testing.T) {
	c := &candidate{origin: "ARN", dest: "GRO", departDate: "2027-03-10", returnDate: "2027-03-17", ground: [4]float64{35, 20, 20, 35}, transferCost: 110, currency: "EUR",
		flights: []models.FlightResult{{Price: 100, Currency: "EUR", Legs: []models.FlightLeg{
			{ArrivalTime: "2027-03-11T01:00"}, {Direction: "inbound", ArrivalTime: "2027-03-18T00:30"}}}}}
	var days []string
	for _, l := range candidateToOption(c, 1, asked()).Legs {
		if l.Type == "ground" {
			days = append(days, l.Date)
		}
	}
	if want := []string{"2027-03-10", "2027-03-11", "2027-03-17", "2027-03-18"}; !slices.Equal(days, want) {
		t.Errorf("transfers on %v, want %v", days, want)
	}
}

// A day is skipped only when the wide search named that exact pair; a fare for a
// trip another search also prices joins it instead of standing twice.
func TestWindow_JoinsTheOtherSearches(t *testing.T) {
	stubWindow(t, func(a wideAsk) ([]models.FlightResult, error) {
		if len(a.origins) > 1 {
			return nil, nil
		}
		return []models.FlightResult{
			fare(150, "HEL", "BCN", "2027-03-09", "BCN", "HEL", "2027-03-16"),
			fare(190, "HEL", "BCN", "2027-03-10", "BCN", "HEL", "2027-03-17"),
		}, nil
	})
	got, searched := optimizeWith(t, asked(), nil)
	if slices.Contains(*searched, "HEL BCN 2027-03-09 2027-03-16") || !slices.Contains(*searched, "HEL BCN 2027-03-11 2027-03-18") {
		t.Errorf("searched %v, want every flex day but the 9th", *searched)
	}
	if len(got.Options) != 2 || got.Options[0].AllInCost != 150 || got.Baseline.AllInCost != 190 {
		t.Errorf("options %+v, baseline %+v; want 150 and the asked trip at 190", got.Options, got.Baseline)
	}
}

// The asked trip gets the wide search's fare when its own search finds none, and
// a fare's warning reaches the option.
func TestWindow_PricesTheAskedTripAndKeepsWarnings(t *testing.T) {
	f := fare(190, "HEL", "BCN", "2027-03-10", "BCN", "HEL", "2027-03-17")
	f.Warnings = []string{"Self-connect: separate tickets."}
	stubWindow(t, func(wideAsk) ([]models.FlightResult, error) { return []models.FlightResult{f}, nil })
	in := asked()
	got, _ := optimizeWith(t, in, func(string, string, string, string) []models.FlightResult { return []models.FlightResult{{}} })
	if got.Baseline == nil || got.Baseline.AllInCost != 190 || !strings.Contains(got.Options[0].Legs[0].Notes, "Self-connect") {
		t.Errorf("baseline %+v, options %+v", got.Baseline, got.Options)
	}
	if strings.Contains(got.Note, "has no price") {
		t.Errorf("note %q denies the price shown", got.Note)
	}
}

func TestWindow_OneOptionPerSetOfAirports(t *testing.T) {
	stubWindow(t, func(wideAsk) ([]models.FlightResult, error) {
		return []models.FlightResult{
			fare(52, "TLL", "BCN", "2027-03-09", "BCN", "TLL", "2027-03-18"),
			fare(50, "TLL", "BCN", "2027-03-10", "BCN", "TLL", "2027-03-18"),
			fare(51, "TLL", "BCN", "2027-03-11", "BCN", "TLL", "2027-03-19"),
		}, nil
	})
	got, _ := optimizeWith(t, asked(), nil)
	if len(got.Options) != 2 || got.Options[0].BaseCost != 50 {
		t.Errorf("options %+v, want the cheapest days from Tallinn and the asked trip", got.Options)
	}
}

// The replay's wide search answers as Kiwi was seen to: cheapest first by the
// fare alone, and only a few pairs of days (15 rows held 7 pairs on average).
const replayPairs = 7

func init() {
	// Tests that do not look at the wide search must not reach Kiwi.
	searchAnyDates = func(context.Context, []string, []string, string, string, int, flights.SearchOptions) ([]models.FlightResult, error) {
		return nil, nil
	}
	replaySource = append(replaySource, func(t *testing.T, r *recorded) {
		stubWindow(t, func(a wideAsk) ([]models.FlightResult, error) {
			r.mu.Lock()
			defer r.mu.Unlock()
			r.units++
			var all []models.FlightResult
			for _, from := range a.origins {
				for _, to := range a.dests {
					for d := -a.flex; d <= a.flex; d++ {
						for b := -a.flex; b <= a.flex; b++ {
							out, back := shiftDate(a.depart, d), shiftDate(a.ret, b)
							if a.ret == "" && b != 0 {
								continue
							}
							if f, ok := r.look(from, to, out, back); ok {
								whole := fare(f.Price, from, to, out, to, from, back)
								whole.Currency = f.Currency
								for i := range whole.Legs {
									whole.Legs[i].Airline, whole.Legs[i].AirlineCode = f.Legs[0].Airline, f.Legs[0].AirlineCode
								}
								all = append(all, whole)
							}
						}
					}
				}
			}
			slices.SortStableFunc(all, func(x, y models.FlightResult) int { return cmp.Compare(x.Price, y.Price) })
			return all[:min(len(all), replayPairs)], nil
		})
	})
}

// Fares name the airport, not the city code that was asked. Any airport of the
// city is the asked trip: no transfer, no saving, and the legs name the airport.
func TestWindow_CityCodeTakesEveryAirportOfTheCity(t *testing.T) {
	legs := func(o BookingOption) string {
		var s []string
		for _, l := range o.Legs {
			s = append(s, l.From+"-"+l.To)
		}
		return strings.Join(s, " ")
	}
	for name, tc := range map[string]struct {
		origin, dest string
		found        []models.FlightResult
		want         string
		price        float64
		hacks        int
	}{
		"origin": {"lon", "BCN", []models.FlightResult{
			fare(90, "STN", "BCN", "2027-03-10", "BCN", "LGW", "2027-03-17"),
			fare(10, "MAN", "BCN", "2027-03-10", "BCN", "MAN", "2027-03-17"),
		}, "STN-BCN BCN-LGW", 90, 0},
		"destination": {"BCN", "LON", []models.FlightResult{
			fare(90, "BCN", "LGW", "2027-03-10", "STN", "BCN", "2027-03-17"),
		}, "BCN-LGW STN-BCN", 90, 0},
		"airport in another town": {"STO", "BCN", []models.FlightResult{
			fare(90, "NYO", "BCN", "2027-03-10", "BCN", "VST", "2027-03-17"),
		}, "NYO-BCN BCN-VST", 90, 0},
		"other day": {"LON", "BCN", []models.FlightResult{
			fare(90, "STN", "BCN", "2027-03-10", "BCN", "LGW", "2027-03-17"),
			fare(60, "LTN", "BCN", "2027-03-09", "BCN", "LTN", "2027-03-16"),
		}, "LTN-BCN BCN-LTN", 60, 1},
	} {
		t.Run(name, func(t *testing.T) {
			in := asked()
			in.Origin, in.Destination = tc.origin, tc.dest
			asks := stubWindow(t, func(wideAsk) ([]models.FlightResult, error) { return tc.found, nil })
			got, _ := optimizeWith(t, in, nil)
			best := got.Options[0]
			if legs(best) != tc.want || best.AllInCost != tc.price || best.TransferCost != 0 || len(best.HacksApplied) != tc.hacks {
				t.Errorf("first option %+v, want %s for %v", best, tc.want, tc.price)
			}
			if got.Baseline == nil || got.Baseline.AllInCost != 90 {
				t.Errorf("baseline %+v, want the 90 of the asked days", got.Baseline)
			}
			for _, a := range *asks {
				if slices.Contains(a.origins, "STN") || slices.Contains(a.dests, "STN") {
					t.Errorf("asked %v to %v, want the city code alone", a.origins, a.dests)
				}
			}
		})
	}
}

func TestCityCodeLegs_UnmarkedWayBackNamesNoAirport(t *testing.T) {
	f := fare(90, "STN", "BCN", "2027-03-10", "BCN", "LGW", "2027-03-17")
	for i := range f.Legs {
		f.Legs[i].Direction = ""
	}
	c := &candidate{origin: "LON", dest: "BCN", departDate: "2027-03-10", returnDate: "2027-03-17", flights: []models.FlightResult{f}}
	in := asked()
	in.Origin, in.Destination = "LON", "BCN"
	for _, l := range candidateToOption(c, 1, in).Legs {
		if l.From == l.To || (l.From != "LON" && l.To != "LON") {
			t.Errorf("leg %s to %s, want the asked LON", l.From, l.To)
		}
	}
}
