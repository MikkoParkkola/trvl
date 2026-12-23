package flights

import (
	"context"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/MikkoParkkola/trvl/internal/batchexec"
	"github.com/MikkoParkkola/trvl/internal/models"
	"github.com/MikkoParkkola/trvl/internal/searchctx"
)

// A flight savings pass never starts inside another one, such as a ground
// search's pass whose detectors run flight searches.
func TestAttachFlightHackSaving_NotInsideAnotherPass(t *testing.T) {
	called := false
	withStubComposer(t, func(context.Context, HackComposeRequest) *models.HackSaving {
		called = true
		return nil
	})
	inGroundPass := searchctx.StartSavingsPass(context.Background())
	attachFlightHackSaving(inGroundPass, okFlightResult(), "HEL", "AMS", "2026-12-01", SearchOptions{})
	if called {
		t.Error("flight savings pass started inside another savings pass")
	}
}

// The pass carries the shared marker, so its detectors' own ground and flight
// searches start no pass of their own.
func TestAttachFlightHackSaving_MarksItsPass(t *testing.T) {
	marked := false
	withStubComposer(t, func(ctx context.Context, _ HackComposeRequest) *models.HackSaving {
		marked = searchctx.SavingsPassSuppressed(ctx)
		return nil
	})
	attachFlightHackSaving(context.Background(), okFlightResult(), "HEL", "AMS", "2026-12-01", SearchOptions{})
	if !marked {
		t.Error("the savings pass context does not carry the shared marker")
	}
}

// countingFlightsServer counts runs of the shared search's worker: each run is
// one upstream search. A savings pass asks Google nothing (MIK-11488 RT.7), so
// the count is of worker runs, not Google pages; a run with no rows of its own
// gets one stand-in row so a shared result is observable.
func countingFlightsServer(t *testing.T) (*batchexec.Client, *atomic.Int32) {
	t.Helper()
	client, _, n := countWorker(t, false)
	return client, n
}

// holdFirstFlightsServer is countingFlightsServer whose first worker run is
// held until a second worker run starts, so the two are in flight together.
func holdFirstFlightsServer(t *testing.T) (*batchexec.Client, <-chan struct{}, *atomic.Int32) {
	t.Helper()
	return countWorker(t, true)
}

func countWorker(t *testing.T, holdFirst bool) (*batchexec.Client, <-chan struct{}, *atomic.Int32) {
	t.Helper()
	client, _ := pageCounter(t, rpcBodyAsPage(makeFlightResponseBody(t)))
	var n atomic.Int32
	firstIn, secondIn := make(chan struct{}), make(chan struct{})
	real := flightsCore
	t.Cleanup(func() { flightsCore = real })
	flightsCore = func(ctx context.Context, c *batchexec.Client, from, to, day string, o SearchOptions) (*models.FlightSearchResult, error) {
		switch n.Add(1) {
		case 1:
			if holdFirst {
				close(firstIn)
				// Held until the second search runs its own worker. If it
				// wrongly joins this one instead, nothing else can release
				// it: the fail-safe ends the hold and fails the test.
				select {
				case <-secondIn:
				case <-time.After(30 * time.Second):
					t.Error("the second search never ran its own worker within 30 s")
				}
			}
		case 2:
			close(secondIn)
		}
		res, err := real(ctx, c, from, to, day, o)
		if res != nil && len(res.Flights) == 0 {
			res.Flights = []models.FlightResult{{Provider: "kiwi", Price: 99, Currency: "EUR"}}
			res.Count, res.Success, err = 1, true, nil
		}
		return res, err
	}
	return client, firstIn, &n
}

// concurrentPair starts first, waits until its request is held upstream, then
// starts second, and returns both results.
func concurrentPair(t *testing.T, firstIn <-chan struct{}, first, second func() *models.FlightSearchResult) (*models.FlightSearchResult, *models.FlightSearchResult) {
	t.Helper()
	a, b := make(chan *models.FlightSearchResult, 1), make(chan *models.FlightSearchResult, 1)
	go func() { a <- first() }()
	select {
	case <-firstIn:
	case <-time.After(30 * time.Second):
		t.Fatal("the first search's request never reached the fake upstream within 30 s")
	}
	go func() { b <- second() }()
	return <-a, <-b
}

// Two detectors asking the same flight query within one savings pass cause
// one upstream search, even one after the other; each gets its own deep copy.
func TestSearchFlights_SameQueryOncePerSavingsPass(t *testing.T) {
	client, reqs := countingFlightsServer(t)
	pass := searchctx.StartSavingsPass(context.Background())
	first, err := SearchFlightsWithClient(pass, client, "HEL", "NRT", "2026-06-15", SearchOptions{})
	if err != nil || first == nil || len(first.Flights) == 0 {
		t.Fatalf("first search: %+v, %v", first, err)
	}
	second, err := SearchFlightsWithClient(pass, client, "HEL", "NRT", "2026-06-15", SearchOptions{})
	if err != nil || second == nil || len(second.Flights) == 0 {
		t.Fatalf("second search: %+v, %v", second, err)
	}
	if n := reqs.Load(); n != 1 {
		t.Errorf("upstream requests = %d, want 1 within one pass", n)
	}
	if len(first.Flights[0].Legs) > 0 {
		first.Flights[0].Legs[0].FlightNumber = "EDITED"
		if second.Flights[0].Legs[0].FlightNumber == "EDITED" {
			t.Error("callers share flight legs: one detector's edit leaks into another's result")
		}
	}
	if _, err := SearchFlightsWithClient(WithGoogleGrant(context.Background()), client, "HEL", "NRT", "2026-06-15", SearchOptions{}); err != nil || reqs.Load() != 2 {
		t.Errorf("a search outside the pass was memoized: %d requests, err %v", reqs.Load(), err)
	}
}

// A test override replaces the whole search, so it is never memoized.
func TestSearchFlights_OverrideBypassesMemo(t *testing.T) {
	var calls atomic.Int32
	opts := SearchOptions{SearchOverride: func(context.Context, string, string, string, SearchOptions) (*models.FlightSearchResult, error) {
		calls.Add(1)
		return &models.FlightSearchResult{Success: true}, nil
	}}
	pass := searchctx.StartSavingsPass(context.Background())
	for range 2 {
		if _, err := SearchFlights(pass, "HEL", "BCN", "2026-12-01", opts); err != nil {
			t.Fatal(err)
		}
	}
	if n := calls.Load(); n != 2 {
		t.Errorf("override ran %d times, want 2 (no memo)", n)
	}
}

// skiplaggedRow returns the Skiplagged provider status of a result.
func skiplaggedRow(r *models.FlightSearchResult) models.ProviderStatus {
	if r != nil {
		for _, st := range r.ProviderStatuses {
			if st.ID == "skiplagged" {
				return st
			}
		}
	}
	return models.ProviderStatus{}
}

const skiplaggedSuppressedMsg = "one-way Skiplagged skipped"

// A round-trip leg (one-way Skiplagged suppressed) and a plain one-way for the
// same route, concurrent on one client in one pass, do not share a call: each
// keeps its own Skiplagged answer.
func TestSearchFlights_SkiplaggedSuppressedLegNotSharedWithOneWay(t *testing.T) {
	client, firstIn, reqs := holdFirstFlightsServer(t)
	pass := searchctx.StartSavingsPass(context.Background())
	legRes, oneWayRes := concurrentPair(t, firstIn,
		func() *models.FlightSearchResult {
			r, _ := SearchFlightsWithClient(disableSkiplaggedOneWay(pass), client, "HEL", "NRT", "2026-12-04", SearchOptions{})
			return r
		},
		func() *models.FlightSearchResult {
			r, _ := SearchFlightsWithClient(pass, client, "HEL", "NRT", "2026-12-04", SearchOptions{})
			return r
		})
	if n := reqs.Load(); n != 2 {
		t.Errorf("upstream requests = %d, want 2: the suppressed leg and the one-way shared a call", n)
	}
	if row := skiplaggedRow(legRes); !strings.Contains(row.Error, skiplaggedSuppressedMsg) {
		t.Errorf("leg Skiplagged row = %+v, want the round-trip suppression", row)
	}
	if row := skiplaggedRow(oneWayRes); strings.Contains(row.Error, skiplaggedSuppressedMsg) {
		t.Errorf("one-way Skiplagged row = %+v: it got the leg's suppression", row)
	}
}

// The same pair one after the other on one client in one pass: the memo must
// keep them apart, so the one-way does not get the leg's memoized result.
func TestSearchFlights_SkiplaggedSuppressedLegNotMemoizedForOneWay(t *testing.T) {
	client, reqs := countingFlightsServer(t)
	pass := searchctx.StartSavingsPass(context.Background())
	legRes, _ := SearchFlightsWithClient(disableSkiplaggedOneWay(pass), client, "HEL", "NRT", "2026-12-05", SearchOptions{})
	oneWayRes, _ := SearchFlightsWithClient(pass, client, "HEL", "NRT", "2026-12-05", SearchOptions{})
	if n := reqs.Load(); n != 2 {
		t.Errorf("upstream requests = %d, want 2: the one-way reused the leg's memo entry", n)
	}
	if row := skiplaggedRow(legRes); !strings.Contains(row.Error, skiplaggedSuppressedMsg) {
		t.Errorf("leg Skiplagged row = %+v, want the round-trip suppression", row)
	}
	if row := skiplaggedRow(oneWayRes); strings.Contains(row.Error, skiplaggedSuppressedMsg) {
		t.Errorf("one-way Skiplagged row = %+v: it got the leg's memoized suppression", row)
	}
}

// A search inside a savings pass runs without one. A concurrent top-level
// search for the same query on the same client keeps its own call and saving.
func TestSearchFlights_SuppressedSearchNotSharedWithTopLevel(t *testing.T) {
	withStubComposer(t, func(context.Context, HackComposeRequest) *models.HackSaving {
		return &models.HackSaving{Type: "stub"}
	})
	client, firstIn, reqs := holdFirstFlightsServer(t)
	supRes, topRes := concurrentPair(t, firstIn,
		func() *models.FlightSearchResult {
			r, _ := SearchFlightsWithClient(searchctx.StartSavingsPass(context.Background()), client, "HEL", "NRT", "2026-06-15", SearchOptions{})
			return r
		},
		func() *models.FlightSearchResult {
			r, _ := SearchFlightsWithClient(WithGoogleGrant(context.Background()), client, "HEL", "NRT", "2026-06-15", SearchOptions{})
			return r
		})
	if n := reqs.Load(); n != 2 {
		t.Errorf("upstream requests = %d, want 2: the in-pass and top-level searches shared a call", n)
	}
	if topRes == nil || topRes.HackSaving == nil {
		t.Errorf("top-level search has no saving: %+v", topRes)
	}
	if supRes != nil && supRes.HackSaving != nil {
		t.Errorf("search inside a savings pass got a saving: %+v", supRes.HackSaving)
	}
}

// DepartureFlexDays changes the query (Kiwi searches the flex window), so two
// concurrent searches that differ only in it do not share a call.
func TestSearchFlights_DifferentFlexDaysDoNotJoin(t *testing.T) {
	client, firstIn, reqs := holdFirstFlightsServer(t)
	concurrentPair(t, firstIn,
		func() *models.FlightSearchResult {
			r, _ := SearchFlightsWithClient(WithGoogleGrant(context.Background()), client, "HEL", "NRT", "2026-12-06", SearchOptions{})
			return r
		},
		func() *models.FlightSearchResult {
			r, _ := SearchFlightsWithClient(WithGoogleGrant(context.Background()), client, "HEL", "NRT", "2026-12-06", SearchOptions{DepartureFlexDays: 3})
			return r
		})
	if n := reqs.Load(); n != 2 {
		t.Errorf("upstream requests = %d, want 2: searches with different flex days shared a call", n)
	}
}
