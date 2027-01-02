package optimizer

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/batchexec"
	"github.com/MikkoParkkola/trvl/internal/faretruth"
	"github.com/MikkoParkkola/trvl/internal/flights"
	"github.com/MikkoParkkola/trvl/internal/models"
)

// This replay runs the best-trip search on recorded fares and compares its
// first option with the true cheapest trip (internal/faretruth). It uses only
// what older versions of the search also have, so it can be copied into them.

// replayExtra replaces what only some versions of the search have.
var replayExtra []func(*testing.T)

// replaySource does the same with the recorded fares at hand.
var replaySource []func(*testing.T, *recorded)

// recorded answers searches from one day of fares, as a source would: the
// cheapest ticket for exactly the asked airports and days.
type recorded struct {
	day   *faretruth.Day
	mu    sync.Mutex
	units int
	trips map[string]map[string]faretruth.Trip // by what an option shows, then by return day
}

func (r *recorded) answer(from, to, depart, back string) (models.FlightResult, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.units++
	return r.look(from, to, depart, back)
}

// look reads the record without counting a search.
func (r *recorded) look(from, to, depart, back string) (models.FlightResult, bool) {
	q := faretruth.Question{Search: r.day.Search, From: from, To: to, Depart: depart, Return: back}
	trip, ok := r.day.Exact(q)
	if !ok {
		return models.FlightResult{}, false
	}
	price := float64(trip.Cost(q)) / 100
	key := shown(from, to, depart, price)
	if r.trips[key] == nil {
		r.trips[key] = map[string]faretruth.Trip{}
	}
	r.trips[key][back] = trip
	code := trip.Out[0].Airline
	return models.FlightResult{Price: price, Currency: "USD", Legs: []models.FlightLeg{{Airline: code, AirlineCode: code}}}, true
}

// trip tells which answer an option was made of: by its two flights, or, in
// versions that show the outbound only, when just one answer looks the same.
func (r *recorded) trip(o BookingOption) (faretruth.Trip, faretruth.Status) {
	var flown []Leg
	for _, leg := range o.Legs {
		if leg.Type == "flight" {
			flown = append(flown, leg)
		}
	}
	if len(flown) == 2 && flown[1].From == flown[0].To && flown[1].To == flown[0].From {
		if trip, ok := r.trips[shown(flown[0].From, flown[0].To, flown[0].Date, flown[0].Price)][flown[1].Date]; ok {
			return trip, faretruth.Answered
		}
	}
	if len(flown) == 1 {
		if trips := r.trips[shown(flown[0].From, flown[0].To, flown[0].Date, flown[0].Price)]; len(trips) == 1 {
			for _, trip := range trips {
				return trip, faretruth.Answered
			}
		}
	}
	return faretruth.Trip{}, faretruth.Unclear
}

func shown(from, to, depart string, price float64) string {
	raw, _ := json.Marshal([]any{from, to, depart, price})
	return string(raw)
}

type refuseNetwork struct{ t *testing.T }

func (r refuseNetwork) RoundTrip(req *http.Request) (*http.Response, error) {
	r.t.Errorf("the replay asked the network: %s", req.URL.Host)
	return nil, errors.New("no network in a replay")
}

// replay asks one question and gives the first option as an offer.
func replay(t *testing.T, day *faretruth.Day, q faretruth.Question) faretruth.Offer {
	t.Helper()
	r := &recorded{day: day, trips: map[string]map[string]faretruth.Trip{}}
	savedSearch, savedCalendar, savedNet := candidateSearch, searchCalendar, http.DefaultTransport
	defer func() { candidateSearch, searchCalendar, http.DefaultTransport = savedSearch, savedCalendar, savedNet }()
	http.DefaultTransport = refuseNetwork{t}
	for _, source := range replaySource {
		source(t, r)
	}
	candidateSearch = func(_ context.Context, _ *batchexec.Client, from, to, depart string, o flights.SearchOptions) (*models.FlightSearchResult, error) {
		f, ok := r.answer(from, to, depart, o.ReturnDate)
		if !ok {
			return &models.FlightSearchResult{Error: "no recorded fare"}, nil
		}
		return &models.FlightSearchResult{Success: true, Count: 1, Flights: []models.FlightResult{f}}, nil
	}
	searchCalendar = func(_ context.Context, from, to string, o flights.CalendarOptions) (*models.DateSearchResult, error) {
		res := &models.DateSearchResult{Success: true}
		for date := o.FromDate; date <= o.ToDate; date = shiftDate(date, 1) {
			back := ""
			if o.RoundTrip {
				back = shiftDate(date, o.TripLength)
			}
			if f, ok := r.answer(from, to, date, back); ok {
				res.Dates = append(res.Dates, models.DatePriceResult{Date: date, ReturnDate: back, Price: f.Price, Currency: "USD"})
			}
		}
		return res, nil
	}

	offer := faretruth.Offer{Question: q, Status: faretruth.Unanswered}
	got, err := Optimize(t.Context(), OptimizeInput{
		Origin: q.From, Destination: q.To, DepartDate: q.Depart, ReturnDate: q.Return,
		FlexDays: 3, Guests: 1, Currency: "USD", CarryOnOnly: true,
	})
	offer.Units = r.units
	if err != nil {
		t.Error("the search refused a question") // no details: the set may be sealed
	}
	if got == nil || len(got.Options) == 0 {
		return offer
	}
	first := got.Options[0]
	offer.Ground, offer.Shown = first.TransferCost, first.AllInCost
	offer.Trip, offer.Status = r.trip(first)
	return offer
}

func replaySetup(t *testing.T) {
	t.Helper()
	for _, extra := range replayExtra {
		extra(t)
	}
}

func TestFareTruthReplay_KnownDay(t *testing.T) {
	replaySetup(t)
	var tickets []faretruth.Ticket
	add := func(from, to, date string, cents int64) {
		d, err := models.ParseDate(date)
		if err != nil {
			t.Fatal(err)
		}
		tickets = append(tickets, faretruth.Ticket{From: from, To: to, Date: date, Dep: d.Unix() + 40000, Arr: d.Unix() + 50000, Cents: cents, Airline: "DL"})
	}
	add("BOS", "ATL", "2022-05-10", 20000)
	add("BOS", "ATL", "2022-05-12", 9000)
	add("ATL", "BOS", "2022-05-15", 20000)
	add("ATL", "BOS", "2022-05-17", 15000)
	add("ATL", "BOS", "2022-05-14", 5000) // cheapest with the 12th, but only when each date moves alone
	day := faretruth.NewDay("2022-04-20", tickets)
	q := faretruth.Question{Search: "2022-04-20", From: "BOS", To: "ATL", Depart: "2022-05-10", Return: "2022-05-15"}

	got := replay(t, day, q)
	if got.Status != faretruth.Answered || got.Trip.Cost(q) != 14000 || got.Trip.Back[0].Date != "2022-05-14" {
		t.Errorf("offer %+v, want 140.00 with the return on the 14th", got)
	}
	// Seven days of the calendar, the asked trip, the two wide requests, and four
	// of the five days the calendar found no fare for, each on its own; the wide
	// search found the fifth's trip.
	if got.Shown != 140 || got.Units != 14 {
		t.Errorf("shown %v with %d searches, want 140 with 14", got.Shown, got.Units)
	}
	r := &recorded{trips: map[string]map[string]faretruth.Trip{shown("BOS", "ATL", "2022-05-10", 200): {"": got.Trip}}}
	leg := Leg{Type: "flight", From: "BOS", To: "ATL", Date: "2022-05-10", Price: 200}
	if _, status := r.trip(BookingOption{Legs: []Leg{leg}}); status != faretruth.Answered {
		t.Error("one flight with one matching answer must be told")
	}
	if _, status := r.trip(BookingOption{Legs: []Leg{leg, leg}}); status != faretruth.Unclear {
		t.Error("a second flight must make the option unclear, not be scored by one of them")
	}
	scores := faretruth.Score(map[string]*faretruth.Day{day.Search: day}, []faretruth.Offer{got})
	if scores[faretruth.ScopeTogether].Outside != 1 || scores[faretruth.ScopeDates].Found != 1 {
		t.Errorf("scores %+v, want outside with dates together, found with each date alone", scores)
	}

	q.Depart, q.Return = "2022-07-01", ""
	if got := replay(t, day, q); got.Status != faretruth.Unanswered {
		t.Errorf("no fare recorded, yet %+v", got)
	}
}

// TestFareTruthReplay answers the questions of a folder made with cmd/fare-truth
// (days/*.csv, questions.json) and writes report.txt and offers.json there. The
// test itself says only that it ran, so a sealed set stays sealed. Run it without
// a network: the refusal here covers only the default HTTP client.
func TestFareTruthReplay(t *testing.T) {
	dir := os.Getenv("TRVL_FARE_TRUTH_DIR")
	if dir == "" {
		t.Skip("TRVL_FARE_TRUTH_DIR names no folder of recorded fares")
	}
	replaySetup(t)
	must := func(err error) {
		if err != nil {
			_ = os.WriteFile(filepath.Join(dir, "error.txt"), []byte(err.Error()), 0o600)
			t.Fatal("stopped: the reason is in error.txt in the folder")
		}
	}
	for _, old := range []string{"report.txt", "offers.json", "error.txt"} {
		if err := os.Remove(filepath.Join(dir, old)); err != nil && !os.IsNotExist(err) {
			must(err)
		}
	}
	raw, err := os.ReadFile(filepath.Join(dir, "questions.json"))
	must(err)
	var questions []faretruth.Question
	must(json.Unmarshal(raw, &questions))
	days := map[string]*faretruth.Day{}
	var offers []faretruth.Offer
	for _, q := range questions {
		if days[q.Search] == nil {
			days[q.Search], err = faretruth.ReadDay(filepath.Join(dir, "days", q.Search+".csv"))
			must(err)
		}
		offers = append(offers, replay(t, days[q.Search], q))
	}
	if t.Failed() {
		t.Fatal("no report: a question failed or asked the network")
	}
	raw, err = json.Marshal(offers)
	must(err)
	must(os.WriteFile(filepath.Join(dir, "offers.json"), raw, 0o600))
	must(os.WriteFile(filepath.Join(dir, "report.txt"), []byte(faretruth.Report(days, offers)), 0o600))
	t.Logf("answered %d questions", len(offers))
}
