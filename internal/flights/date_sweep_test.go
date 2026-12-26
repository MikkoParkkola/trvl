package flights

import (
	"context"
	"net/http"
	"slices"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/batchexec"
	"github.com/MikkoParkkola/trvl/internal/models"
)

// MIK-11488: a per-day date sweep never asks Google Flights. The tests are
// split by layer, because Kiwi and Skiplagged run only under the production
// shared client and cannot answer offline:
//   - every sweep day runs with the sweep marker, and its rows reach the sweep
//     result (searchDateFlights stubbed);
//   - a search carrying the marker sends zero Google requests, one-way and
//     round trip (real search path, stub Google);
//   - the calendar fallback, the route the trip optimizer and smart dates
//     take into a sweep, sets the same marker inside SearchDates.

// sweepDays answers every day with one Kiwi row and records whether each day
// ran with the sweep marker.
func sweepDays(t *testing.T) (marked, days *atomic.Int32) {
	t.Helper()
	marked, days = new(atomic.Int32), new(atomic.Int32)
	prev := searchDateFlights
	t.Cleanup(func() { searchDateFlights = prev })
	searchDateFlights = func(ctx context.Context, c *batchexec.Client, _, _, _ string, _ SearchOptions) (*models.FlightSearchResult, error) {
		days.Add(1)
		// Marked, and on the shared client, the only one Kiwi and Skiplagged
		// answer through.
		if inDateSweep(ctx) && !googleEligible(ctx) && c == batchexec.SharedClient() {
			marked.Add(1)
		}
		return &models.FlightSearchResult{Success: true, Count: 1, Flights: []models.FlightResult{
			{Price: 99, Currency: "EUR", Provider: "kiwi"},
		}}, nil
	}
	return marked, days
}

func TestDateSweepDaysSkipGoogleAndKeepOtherRows(t *testing.T) {
	noKiwiWeeks(t)
	noCalendar(t)
	for _, rt := range []bool{false, true} {
		marked, days := sweepDays(t)
		opts := DateSearchOptions{FromDate: "2027-03-01", ToDate: "2027-03-31", RoundTrip: rt, Duration: 7}
		res, err := SearchDates(context.Background(), "HEL", "BCN", opts)
		if err != nil || !res.Success {
			t.Fatalf("round trip %v: sweep failed: %v %+v", rt, err, res)
		}
		if days.Load() != 31 || marked.Load() != 31 {
			t.Fatalf("round trip %v: %d of %d days ran with the sweep marker, want all 31", rt, marked.Load(), days.Load())
		}
		if res.Count != 31 || res.Note != dateSweepNote {
			t.Fatalf("round trip %v: %d dates priced, note %q; want 31 and the note", rt, res.Count, res.Note)
		}
	}
}

// The calendar fallback (trip optimizer, smart dates) runs the sweep with the
// marker set.
func TestCalendarFallbackSweepCarriesTheMarker(t *testing.T) {
	noKiwiWeeks(t)
	marked, days := sweepDays(t)
	res, _ := searchCalendarFallback(context.Background(), "HEL", "BCN", CalendarOptions{FromDate: "2027-03-01", ToDate: "2027-03-03"})
	if days.Load() != 3 || marked.Load() != 3 || res.Note != dateSweepNote {
		t.Fatalf("calendar fallback: %d of %d days marked, note %q", marked.Load(), days.Load(), res.Note)
	}
}

// A search carrying the sweep marker sends no Google page request, one-way or
// round trip, and says Google was skipped.
func TestSweepMarkedSearchSendsNoGoogleRequest(t *testing.T) {
	page, _ := livePage(t)
	g := &googleStub{status: http.StatusOK, body: page}
	c := g.start(t)
	ctx := withDateSweep(context.Background())
	for _, ret := range []string{"", "2026-08-25"} {
		res, _ := SearchFlightsWithClient(ctx, c, "BER", "BCN", "2026-08-18", SearchOptions{ReturnDate: ret, NoHacks: true, afklmNewProvider: noAFKLM})
		if g.pages.Load() != 0 {
			t.Fatalf("return %q: %d Google page requests from a sweep day, want 0", ret, g.pages.Load())
		}
		want := map[string]bool{"google_flights": false}
		if ret != "" {
			want = map[string]bool{"native_roundtrip:google_flights": false, "outbound:google_flights": false, "inbound:google_flights": false}
		}
		for _, st := range res.ProviderStatuses {
			if _, ok := want[st.ID]; ok {
				want[st.ID] = st.Status == models.StatusSkipped
			}
		}
		for id, skipped := range want {
			if !skipped {
				t.Fatalf("return %q: status %s missing or not skipped: %+v", ret, id, res.ProviderStatuses)
			}
		}
	}
}

// A sweep day and a user's own search for the same date never share a
// result: the marker is in the singleflight key. Run side by side, the
// user's search still carries Google rows.
func TestSweepDayAndRealSearchDoNotShare(t *testing.T) {
	opts := SearchOptions{NoHacks: true, afklmNewProvider: noAFKLM}
	page, _ := livePage(t)
	g := &googleStub{status: http.StatusOK, body: page}
	c := g.start(t)
	sweep := withDateSweep(context.Background())
	if flightQueryKey(sweep, c, "BER", "BCN", "2026-08-18", opts) == flightQueryKey(context.Background(), c, "BER", "BCN", "2026-08-18", opts) {
		t.Fatal("a sweep day and a real search share one singleflight key")
	}
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		_, _ = SearchFlightsWithClient(sweep, c, "BER", "BCN", "2026-08-18", opts)
	}()
	res, _ := SearchFlightsWithClient(WithGoogleGrant(context.Background()), c, "BER", "BCN", "2026-08-18", opts)
	wg.Wait()
	if len(res.Flights) == 0 || g.pages.Load() != 1 {
		t.Fatalf("real search beside a sweep day: %d rows, %d page requests; want rows and 1", len(res.Flights), g.pages.Load())
	}
}

// MIK-11971 FD.5: every searched day is reported once, in order.
func TestDateSearchSaysHowFarItIs(t *testing.T) {
	noKiwiWeeks(t)
	noCalendar(t)
	for _, rt := range []bool{false, true} {
		sweepDays(t)
		var got []int
		wantNights := 0
		if rt {
			wantNights = 4
		}
		ctx := WithDateProgress(t.Context(), func(nights, done, total int) {
			if nights != wantNights || total != 10 {
				t.Errorf("round trip %v: %d nights, %d days in all; want %d and 10", rt, nights, total, wantNights)
			}
			got = append(got, done)
		})
		opts := DateSearchOptions{FromDate: "2027-03-01", ToDate: "2027-03-10", RoundTrip: rt, Duration: 4}
		if _, err := SearchDates(ctx, "HEL", "BCN", opts); err != nil {
			t.Fatal(err)
		}
		if want := []int{1, 2, 3, 4, 5, 6, 7, 8, 9, 10}; !slices.Equal(got, want) {
			t.Errorf("round trip %v: days done %v, want %v", rt, got, want)
		}
	}
}
