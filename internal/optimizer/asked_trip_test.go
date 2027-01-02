package optimizer

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/MikkoParkkola/trvl/internal/batchexec"
	"github.com/MikkoParkkola/trvl/internal/flights"
	"github.com/MikkoParkkola/trvl/internal/models"
)

func stubCandidateSearch(t *testing.T, f func(from, to, day string) (*models.FlightSearchResult, error)) {
	t.Helper()
	before := candidateSearch
	t.Cleanup(func() { candidateSearch = before })
	candidateSearch = func(_ context.Context, _ *batchexec.Client, from, to, day string, _ flights.SearchOptions) (*models.FlightSearchResult, error) {
		return f(from, to, day)
	}
}

func askedTrip() *candidate {
	return &candidate{origin: "HEL", dest: "BCN", departDate: "2027-03-10", strategy: baselineStrategy}
}

// Old behaviour caught: the asked trip waited for the flexible dates, which may
// take half of the time. Here the range ends only when the asked trip started.
func TestAskedTrip_StartsBeforeTheFlexibleDatesEnd(t *testing.T) {
	started := make(chan struct{})
	stubCandidateSearch(t, func(_, _, _ string) (*models.FlightSearchResult, error) {
		close(started)
		return &models.FlightSearchResult{Success: true, Flights: []models.FlightResult{{Price: 100, Currency: "EUR"}}}, nil
	})
	prev := searchCalendar
	t.Cleanup(func() { searchCalendar = prev })
	inTime := false
	searchCalendar = func(ctx context.Context, _, _ string, _ flights.CalendarOptions) (*models.DateSearchResult, error) {
		select {
		case <-started:
			inTime = true
		case <-ctx.Done():
		}
		return &models.DateSearchResult{Success: true, Dates: []models.DatePriceResult{{Date: "2027-03-09", Price: 90, Currency: "EUR"}}}, nil
	}
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
	defer cancel()
	in := flexInput()
	in.MaxAPICalls = 15
	asked := askedTrip()
	noWindow(t)
	if _, note := searchCandidates(ctx, []*candidate{flexCandidate("2027-03-09"), asked}, nil, in); note != "" {
		t.Errorf("note %q, want none", note)
	}
	if !inTime || !asked.searched {
		t.Errorf("asked trip started before the range ended: %v, priced: %v; want both", inTime, asked.searched)
	}
}

// Old behaviour caught: an asked trip without a price was left out in silence.
func TestAskedTrip_WithoutAPriceIsNamedWithTheReason(t *testing.T) {
	stubFlexCalendar(t, &models.DateSearchResult{Success: true, Partial: "partial: 1 of 7 days not searched."})
	for want, answer := range map[string]func() (*models.FlightSearchResult, error){
		"has no price: kiwi: HTTP 500.": func() (*models.FlightSearchResult, error) { return nil, errors.New("kiwi: HTTP 500") },
		"has no price: all sources refused.": func() (*models.FlightSearchResult, error) {
			return &models.FlightSearchResult{Error: "all sources refused."}, nil
		},
		"has no price: no source returned a fare.": func() (*models.FlightSearchResult, error) { return &models.FlightSearchResult{Success: true}, nil },
	} {
		stubCandidateSearch(t, func(_, _, _ string) (*models.FlightSearchResult, error) { return answer() })
		in := flexInput()
		in.MaxAPICalls = 15
		_, note := searchCandidates(t.Context(), []*candidate{askedTrip(), flexCandidate("2027-03-09")}, nil, in)
		if !strings.HasPrefix(note, "The trip you asked for (HEL to BCN, 2027-03-10) "+want) || !strings.Contains(note, "1 of 7 days") {
			t.Errorf("note %q, want it to start with the asked trip and %q", note, want)
		}
	}
}
