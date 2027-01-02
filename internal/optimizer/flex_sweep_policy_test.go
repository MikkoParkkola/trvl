package optimizer

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/batchexec"
	"github.com/MikkoParkkola/trvl/internal/flights"
	"github.com/MikkoParkkola/trvl/internal/models"
)

// MIK-11523 (review of 1039 with 1038): a flex day the sweep left unpriced is
// searched under the sweep's own policy, so Google is not asked once per day,
// and a day the budget cannot cover is named.

// googleCounter is a local server that refuses every request and counts the
// ones aimed at Google Flights' results page.
func googleCounter(t *testing.T) (*batchexec.Client, *atomic.Int64) {
	t.Helper()
	var google atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Path, "/travel/flights") {
			google.Add(1)
		}
		http.NotFound(w, r)
	}))
	t.Cleanup(srv.Close)
	return batchexec.NewTestClient(srv.URL), &google
}

func TestUnpricedFlexDayDoesNotAskGoogle(t *testing.T) {
	stubFlexCalendar(t, &models.DateSearchResult{Success: true, Partial: "partial: 1 of 7 days not searched."})
	client, google := googleCounter(t)
	in := flexInput()
	in.MaxAPICalls = 15
	searchCandidates(context.Background(), []*candidate{flexCandidate("2027-03-09")}, client, in)
	if n := google.Load(); n != 0 {
		t.Fatalf("an unpriced flex day asked Google %d time(s); the sweep's policy skips Google", n)
	}
}

func TestFlexDayTheBudgetCannotCoverIsNamed(t *testing.T) {
	stubFlexCalendar(t, &models.DateSearchResult{Success: true})
	client, _ := googleCounter(t)
	in := flexInput()
	in.MaxAPICalls = 1 // the baseline takes the one unit; no unit is left for the flex day
	base := &candidate{origin: "HEL", dest: "BCN", departDate: in.DepartDate, strategy: baselineStrategy}
	_, note := searchCandidates(context.Background(), []*candidate{base, flexCandidate("2027-03-09")}, client, in)
	if !strings.Contains(note, "2027-03-09") || !strings.Contains(note, "not priced") {
		t.Fatalf("note %q does not name the unpriced flex day", note)
	}
}

// The baseline search is the user's own search: it carries no sweep marker, so
// it still asks Google.
func TestBaselineSearchStillAsksGoogle(t *testing.T) {
	client, google := googleCounter(t)
	in := flexInput()
	in.MaxAPICalls = 15
	base := &candidate{origin: "HEL", dest: "BCN", departDate: in.DepartDate, strategy: baselineStrategy}
	// The optimiser run is one user action with its one Google page
	// (MIK-11488 RT.7); the baseline must still be the search that uses it.
	searchCandidates(flights.WithGoogleGrant(context.Background()), []*candidate{base}, client, in)
	if google.Load() == 0 {
		t.Fatal("the baseline search did not ask Google: the sweep marker leaked past the flex days")
	}
}

// The flex hint's range search runs under the sweep marker the ordinary flex
// searches then share (stop list included).
func TestFlexHintRunsUnderTheSweepMarker(t *testing.T) {
	var seen context.Context
	prev := searchCalendar
	t.Cleanup(func() { searchCalendar = prev })
	searchCalendar = func(ctx context.Context, _, _ string, _ flights.CalendarOptions) (*models.DateSearchResult, error) {
		seen = ctx
		return &models.DateSearchResult{Success: true}, nil
	}
	client, _ := googleCounter(t)
	in := flexInput()
	in.MaxAPICalls = 15
	searchCandidates(context.Background(), []*candidate{flexCandidate("2027-03-09")}, client, in)
	if seen == nil || !flights.InDateSweep(seen) {
		t.Fatal("the flex hint's range search does not run under the date-sweep marker")
	}
}

// What the user gets, counted: one optimiser run with flex days asks Google
// one page, the baseline's; the flex days, searched one by one, ask none
// (MIK-11488 RT.7). A future path that forgets the sweep marker fails here.
func TestFlexDaysAskGoogleNoPage(t *testing.T) {
	stubFlexCalendar(t, &models.DateSearchResult{Success: true})
	client, google := googleCounter(t)
	in := flexInput()
	in.MaxAPICalls = 15
	candidates := []*candidate{flexCandidate("2027-03-08"), flexCandidate("2027-03-09"), flexCandidate("2027-03-11")}
	searchCandidates(flights.WithGoogleGrant(context.Background()), candidates, client, in)
	if n := google.Load(); n != 0 {
		t.Fatalf("flex days alone sent %d Google pages, want 0", n)
	}
	candidates = append(candidates, &candidate{origin: "HEL", dest: "BCN", departDate: in.DepartDate, strategy: baselineStrategy})
	for _, c := range candidates {
		c.searched = false
	}
	searchCandidates(flights.WithGoogleGrant(context.Background()), candidates, client, in)
	if n := google.Load(); n != 1 {
		t.Fatalf("flex days and the baseline sent %d Google pages, want 1 (the baseline's)", n)
	}
}
