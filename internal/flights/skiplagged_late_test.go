package flights

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/MikkoParkkola/trvl/internal/batchexec"
	"github.com/MikkoParkkola/trvl/internal/models"
	"github.com/MikkoParkkola/trvl/internal/searchctx"
	"golang.org/x/time/rate"
)

// lateSkiplagged serves Skiplagged fares, once answer is closed, and counts the
// requests. Any handshake fails the test.
func lateSkiplagged(t *testing.T, answer <-chan struct{}) *atomic.Int32 {
	t.Helper()
	var asked atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var rpc skiplaggedRPCRequest
		_ = json.NewDecoder(r.Body).Decode(&rpc)
		if rpc.Method != "tools/call" {
			t.Errorf("Skiplagged was sent %q; the search needs no handshake", rpc.Method)
		}
		asked.Add(1)
		select {
		case <-answer:
		case <-t.Context().Done(): // a failed test must not wait for its server
		}
		body := fixedSkiplaggedFlightsBody
		if args, _ := json.Marshal(rpc.Params); strings.Contains(string(args), "2027-05-22") {
			body = fixedSkiplaggedRoundTripBody
		}
		_, _ = w.Write([]byte(strings.NewReplacer("HEL", "LIS", "2026-05-", "2027-05-").Replace(body)))
	}))
	t.Cleanup(srv.Close)
	t.Cleanup(skiplaggedSetEndpointForTest(srv.URL))
	wait, limiter := skiplaggedWait, skiplaggedLimiter
	t.Cleanup(func() { skiplaggedWait = wait; skiplaggedLimiter = limiter })
	skiplaggedWait = 50 * time.Millisecond
	skiplaggedLimiter = rate.NewLimiter(rate.Inf, 1)
	return &asked
}

// othersAnswer gives Kiwi one fare a search, or none, and keeps Google silent.
func othersAnswer(t *testing.T, fare bool) {
	t.Helper()
	serveKiwiWeeks(t, func(_ context.Context, day time.Time, _, _ int) (string, int) {
		if !fare {
			return kiwiReply(), http.StatusOK
		}
		return kiwiReply(kiwiFare(day, "06:00:00", 300)), http.StatusOK
	})
	flightBreaker.RecordSuccess("skiplagged") // serveKiwiWeeks turns every other source off
}

func lateRowOf(t *testing.T, statuses []models.ProviderStatus) models.ProviderStatus {
	t.Helper()
	for _, st := range statuses {
		if strings.HasSuffix(st.ID, "skiplagged") {
			return st
		}
	}
	t.Fatalf("no Skiplagged row in %+v", statuses)
	return models.ProviderStatus{}
}

// A search whose caller adds late fares shows its prices without Skiplagged,
// and the Skiplagged-only search gets them from the request already sent.
func TestLateFares_ShownFirstThenFetchedOnce(t *testing.T) {
	answer := make(chan struct{})
	asked := lateSkiplagged(t, answer)
	othersAnswer(t, true)

	res, err := SearchFlights(WithLateFares(t.Context()), "AMS", "LIS", "2027-05-15", SearchOptions{Adults: 1})
	if err != nil || len(res.Flights) == 0 {
		t.Fatalf("err %v, %+v; want Kiwi's fare while Skiplagged answers", err, res)
	}
	row := lateRowOf(t, res.ProviderStatuses)
	if row.Status != models.StatusTimeout || row.FixHintCode != models.FixHintLateFares || !FaresLate(res) {
		t.Errorf("row %+v; want a timeout that names the late fares", row)
	}
	ctx := WithLateFares(t.Context())
	fareFound(ctx, SearchOptions{}, []models.FlightResult{{Price: 90, Currency: "EUR", Legs: make([]models.FlightLeg, 1)}})
	if out := runSkiplaggedProvider(ctx, DefaultClient(), "AMS", "LIS", "2027-05-15", SearchOptions{Adults: 1}); outcomeLive(out) {
		t.Error("the breaker would count a search that did not wait")
	}

	close(answer)
	for adults := range 2 { // the request in flight, then the kept answer; no count means one adult
		late, err := LateFares(t.Context(), "AMS", "LIS", "2027-05-15", SearchOptions{Adults: adults})
		if err != nil || len(late.Flights) == 0 {
			t.Fatalf("late fares: err %v, %+v", err, late)
		}
		late.Flights[0].Price, late.Flights[0].Legs[0].AirlineCode = 1, "XX" // a copy: the next caller must not see it
	}
	again, _ := LateFares(t.Context(), "AMS", "LIS", "2027-05-15", SearchOptions{Adults: 1})
	if again.Flights[0].Price == 1 || again.Flights[0].Legs[0].AirlineCode == "XX" {
		t.Error("a caller changed the kept answer")
	}
	if n := asked.Load(); n != 1 {
		t.Errorf("%d requests, want the one", n)
	}
	if _, err := SearchSkiplagged(t.Context(), "AMS", "LIS", "2027-05-15", SearchOptions{Adults: 2}); err != nil || asked.Load() != 2 {
		t.Errorf("err %v, %d requests; two passengers are another question", err, asked.Load())
	}
}

// Without the mark, or with a timeout the caller chose, the search waits.
func TestLateFares_OthersWait(t *testing.T) {
	for name, tc := range map[string]struct {
		mark bool
		opts SearchOptions
	}{
		"no mark":                  {false, SearchOptions{Adults: 1}},
		"no mark, return":          {false, SearchOptions{Adults: 1, ReturnDate: "2027-05-22"}},
		"explicit timeout":         {true, SearchOptions{Adults: 1, ProviderTimeout: 10 * time.Second}},
		"explicit timeout, return": {true, SearchOptions{Adults: 1, ReturnDate: "2027-05-22", ProviderTimeout: 10 * time.Second}},
	} {
		t.Run(name, func(t *testing.T) {
			ctx := t.Context()
			if tc.mark {
				ctx = WithLateFares(ctx)
			}
			waitsForSkiplagged(ctx, t, true, tc.opts)
		})
	}
}

// waitsForSkiplagged fails the test unless the search has Skiplagged's fares
// although they come after skiplaggedWait.
func waitsForSkiplagged(ctx context.Context, t *testing.T, othersHaveOne bool, opts SearchOptions) {
	t.Helper()
	answer := make(chan struct{})
	asked := lateSkiplagged(t, answer)
	othersAnswer(t, othersHaveOne)
	time.AfterFunc(4*skiplaggedWait, func() { close(answer) })
	res, err := SearchFlights(ctx, "AMS", "LIS", "2027-05-15", opts)
	if err != nil || FaresLate(res) || countProvider(res.Flights, "skiplagged") == 0 || asked.Load() != 1 {
		t.Errorf("err %v, late %v, %d requests, %+v; want a search that waited", err, FaresLate(res), asked.Load(), res)
	}
}

// With no other fare to show, a marked search waits too.
func TestLateFares_NothingElseToShow(t *testing.T) {
	for _, back := range []string{"", "2027-05-22"} {
		waitsForSkiplagged(WithLateFares(t.Context()), t, false, SearchOptions{Adults: 1, ReturnDate: back})
	}
}

func TestFareFound(t *testing.T) {
	fare := func(price float64, stops int) []models.FlightResult {
		return []models.FlightResult{{Price: price, Currency: "EUR", Stops: stops, Legs: make([]models.FlightLeg, stops+1)}}
	}
	for name, tc := range map[string]struct {
		lists [][]models.FlightResult
		want  bool
	}{
		"a fare":         {[][]models.FlightResult{fare(90, 0)}, true},
		"no price":       {[][]models.FlightResult{fare(0, 0)}, false},
		"filtered out":   {[][]models.FlightResult{fare(90, 1)}, false},
		"one way of two": {[][]models.FlightResult{fare(90, 0), nil}, false},
		"over budget":    {[][]models.FlightResult{fare(110, 0), fare(100, 0)}, false},
		"both ways":      {[][]models.FlightResult{fare(90, 0), fare(80, 0)}, true},
	} {
		ctx := WithLateFares(t.Context())
		opts := SearchOptions{Adults: 1, MaxStops: models.NonStop, MaxPrice: 200}
		fareFound(ctx, opts, tc.lists...)
		fareFound(ctx, opts, tc.lists...) // more than one source may report
		got := false
		select {
		case <-lateFaresOf(ctx, opts).priced:
			got = true
		default:
		}
		if got != tc.want {
			t.Errorf("%s: found %v, want %v", name, got, tc.want)
		}
	}
	fareFound(t.Context(), SearchOptions{}, fare(90, 0)) // unmarked: nothing to tell
}

// Google's fares are something to show, for one way and for a return trip.
func TestFareFound_ByGoogle(t *testing.T) {
	for _, tc := range []struct {
		page           []byte
		from, to       string
		day, returning string
	}{
		{oneWayPage(t), "HEL", "NRT", "2026-06-15", ""},
		{[]byte(liveRoundTripPage(t)), "BER", "BCN", "2026-08-18", "2026-08-25"},
	} {
		client, _ := pageCounter(t, tc.page)
		ctx, opts := WithLateFares(WithGoogleGrant(t.Context())), SearchOptions{ReturnDate: tc.returning}
		if _, err := SearchFlightsWithClient(ctx, client, tc.from, tc.to, tc.day, opts); err != nil {
			t.Fatal(err)
		}
		select {
		case <-lateFaresOf(ctx, opts).priced:
		default:
			t.Errorf("%s-%s: Google's fares were not reported", tc.from, tc.to)
		}
	}
}

// The look at nearby days must not count as a fare for the day asked.
func TestFareFound_NotByNearbyDays(t *testing.T) {
	ask, compose := askNearbyDays, composeHackSaving
	t.Cleanup(func() { askNearbyDays, composeHackSaving = ask, compose })
	composeHackSaving = func(context.Context, HackComposeRequest) *models.HackSaving { return nil }
	marked := make(chan bool, 1)
	askNearbyDays = func(ctx context.Context, _ *batchexec.Client, _, _, _ string, opts SearchOptions) []models.FlightResult {
		marked <- lateFaresOf(ctx, opts) != nil
		return nil
	}
	_, stop := withNearbyDays(WithLateFares(searchctx.WantSavings(t.Context())), nil, "AMS", "LIS", "2027-05-15", SearchOptions{})
	defer stop()
	if <-marked {
		t.Error("a nearby day's fare would count")
	}
}

// Late fares of a return trip are return fares, and a request that failed is not
// sent again after the prices were shown.
func TestLateFares_ReturnFaresAndNoSecondRequest(t *testing.T) {
	answer := make(chan struct{})
	close(answer)
	asked := lateSkiplagged(t, answer)
	opts := SearchOptions{Adults: 1, ReturnDate: "2027-05-22"}
	if _, err := LateFares(t.Context(), "AMS", "LIS", "2027-05-15", opts); err == nil || asked.Load() != 0 {
		t.Errorf("err %v, %d requests; want an error and none sent", err, asked.Load())
	}
	if _, err := SearchSkiplagged(t.Context(), "AMS", "LIS", "2027-05-15", opts); err != nil {
		t.Fatal(err)
	}
	res, err := LateFares(t.Context(), "AMS", "LIS", "2027-05-15", opts)
	if err != nil || res.Count != 1 || res.Flights[0].FareType != models.FareRoundTrip {
		t.Errorf("err %v, %+v; want the return fare", err, res)
	}
	opts.ReturnDate = "2027-05-23" // the answer to this one has one-way fares
	if res, err := SearchSkiplagged(t.Context(), "AMS", "LIS", "2027-05-15", opts); err != nil || len(res.Flights) == 0 {
		t.Fatalf("err %v, %+v", err, res)
	}
	if res, _ := LateFares(t.Context(), "AMS", "LIS", "2027-05-15", opts); len(res.Flights) != 0 || res.Count != 0 {
		t.Errorf("%+v; a one-way fare is not cheaper than a return", res)
	}
}

// A named-provider search says how old the kept answer is.
func TestSkiplagged_KeptAnswerSaysItsAge(t *testing.T) {
	answer := make(chan struct{})
	close(answer)
	asked := lateSkiplagged(t, answer)
	ask := func() *models.FlightSearchResult {
		res, err := SearchProviders(t.Context(), []string{"skiplagged"}, "AMS", "LIS", "2027-05-15", SearchOptions{Adults: 1})
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	ask()
	skiplaggedMu.Lock()
	for _, call := range skiplaggedCalls {
		call.ended = call.ended.Add(-2 * skiplaggedFresh)
	}
	skiplaggedMu.Unlock()
	if res := ask(); asked.Load() != 1 || len(res.ProviderStatuses) != 1 || res.ProviderStatuses[0].RetrievedAt == "" {
		t.Errorf("%d requests, rows %+v; want one request and the answer's age", asked.Load(), res.ProviderStatuses)
	}
}

// A shorter pause does not replace a longer one.
func TestSkiplaggedRefusal_KeepsTheLongest(t *testing.T) {
	t.Cleanup(skiplaggedSetEndpointForTest("http://longest.invalid"))
	noteSkiplaggedRefusal(time.Hour)
	noteSkiplaggedRefusal(0)
	if skiplaggedRefusal() == nil {
		t.Error("the shorter pause ended the longer one")
	}
}

// A return trip leaves a late Skiplagged behind too. Without a savings pass it
// does ask it: the mark on its legs must not reach the return search.
func TestLateFares_ReturnTrip(t *testing.T) {
	answer := make(chan struct{})
	defer close(answer)
	asked := lateSkiplagged(t, answer)
	othersAnswer(t, false)
	saved := searchLeg
	t.Cleanup(func() { searchLeg = saved })
	searchLeg = func(ctx context.Context, _ *batchexec.Client, from, to, day string, opts SearchOptions) (*models.FlightSearchResult, error) {
		if lateFaresOf(ctx, opts) != nil {
			t.Error("one way's fare would count as a fare for the return trip")
		}
		leg := models.FlightLeg{
			DepartureAirport: models.AirportInfo{Code: from}, ArrivalAirport: models.AirportInfo{Code: to},
			DepartureTime: day + "T14:00", ArrivalTime: day + "T17:00", AirlineCode: "KL", FlightNumber: "KL1",
		}
		return &models.FlightSearchResult{Success: true, Count: 1, Flights: []models.FlightResult{{Price: 120, Currency: "EUR", Duration: 180, Legs: []models.FlightLeg{leg}}}}, nil
	}
	ctx := context.WithValue(WithLateFares(t.Context()), prefetchCtxKey{}, struct{}{}) // no look-ahead searches
	res, err := SearchFlights(ctx, "AMS", "LIS", "2027-05-15", SearchOptions{Adults: 1, ReturnDate: "2027-05-22"})
	if err != nil || len(res.Flights) == 0 || !FaresLate(res) {
		t.Fatalf("err %v, %+v; want the other fares and a late Skiplagged", err, res)
	}
	if n := asked.Load(); n != 1 {
		t.Errorf("Skiplagged was asked %d times, want once", n)
	}
}

// The savings pass attached to a search never asks Skiplagged: it has no time
// for the answer. The mark reaches one-way and return searches alike.
func TestAttachedSavingsPass_LeavesSkiplaggedAlone(t *testing.T) {
	answer := make(chan struct{})
	close(answer)
	asked := lateSkiplagged(t, answer)
	othersAnswer(t, true)
	saved := composeHackSaving
	t.Cleanup(func() { composeHackSaving = saved })
	composeHackSaving = func(ctx context.Context, _ HackComposeRequest) *models.HackSaving {
		for _, back := range []string{"", "2027-06-22"} {
			_, _ = SearchFlights(ctx, "AMS", "LIS", "2027-06-15", SearchOptions{Adults: 1, ReturnDate: back})
		}
		return nil
	}
	res := &models.FlightSearchResult{Success: true, Flights: []models.FlightResult{{Price: 300, Currency: "EUR"}}}
	attachFlightHackSaving(searchctx.WantSavings(t.Context()), res, "AMS", "LIS", "2027-05-15", SearchOptions{Adults: 1})
	if n := asked.Load(); n != 0 {
		t.Errorf("the pass sent %d requests to Skiplagged", n)
	}
}

// A refusal that names a time is kept to: no retry before it, by any search.
func TestSkiplagged_KeepsToRetryAfter(t *testing.T) {
	answer := make(chan struct{})
	close(answer)
	lateSkiplagged(t, answer)
	var asked atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		asked.Add(1)
		w.Header().Set("Retry-After", "30")
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	t.Cleanup(srv.Close)
	t.Cleanup(skiplaggedSetEndpointForTest(srv.URL))
	for i := range 2 {
		_, err := SearchSkiplagged(t.Context(), "AMS", "LIS", fmt.Sprintf("2027-05-1%d", i), SearchOptions{Adults: 1})
		if models.ClassifyProviderError(err) != models.StatusRateLimited {
			t.Errorf("search %d: %v; want rate limited", i, err)
		}
	}
	if n := asked.Load(); n != 1 {
		t.Errorf("%d requests, want one: the refusal said 30 seconds", n)
	}
}

// A caller that leaves does not end the request, and the next one joins it.
func TestSkiplagged_LeavingCallerKeepsTheRequest(t *testing.T) {
	answer := make(chan struct{})
	asked := lateSkiplagged(t, answer)
	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()
	if _, err := SearchSkiplagged(ctx, "AMS", "LIS", "2027-05-15", SearchOptions{Adults: 1}); err == nil {
		t.Fatal("the caller did not leave")
	}
	close(answer)
	res, err := SearchSkiplagged(t.Context(), "AMS", "LIS", "2027-05-15", SearchOptions{Adults: 1})
	if err != nil || len(res.Flights) == 0 || asked.Load() != 1 {
		t.Errorf("err %v, %d requests; want the fares of the first request", err, asked.Load())
	}
}
