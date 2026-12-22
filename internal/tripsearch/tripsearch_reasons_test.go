package tripsearch

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/batchexec"
	"github.com/MikkoParkkola/trvl/internal/flights"
	"github.com/MikkoParkkola/trvl/internal/models"
)

// MIK-8041: an empty answer with failed providers must surface the failures,
// while a clean empty answer stays an ordinary empty result.
func TestSearchEmptyWithFailedProvidersReportsThem(t *testing.T) {
	statuses := []models.ProviderStatus{
		{ID: "google_flights", Name: "Google Flights (HEL-PRG)", Status: models.StatusRateLimited, Error: "HTTP 403 Forbidden"},
		{ID: "google_flights", Name: "Google Flights (AMS-PRG)", Status: models.StatusCheckedNoHit},
	}
	fake := func(context.Context, []string, []string, string, flights.SearchOptions) (*models.FlightSearchResult, error) {
		return &models.FlightSearchResult{Success: true, ProviderStatuses: statuses, Completeness: models.ComputeCompleteness(statuses)}, nil
	}
	req := Request{Origin: "home", Destination: "PRG", Date: "2026-04-23", TopN: 2, PreferencesOverride: mkPrefs()}

	_, err := Search(context.Background(), req, fake, nil)
	if err == nil || !strings.Contains(err.Error(), "Google Flights (HEL-PRG): blocked") {
		t.Fatalf("an incomplete empty search must report the failed provider, got %v", err)
	}

	clean := statuses[1:]
	cleanFake := func(context.Context, []string, []string, string, flights.SearchOptions) (*models.FlightSearchResult, error) {
		return &models.FlightSearchResult{Success: true, ProviderStatuses: clean, Completeness: models.ComputeCompleteness(clean)}, nil
	}
	res, err := Search(context.Background(), req, cleanFake, nil)
	if err != nil || res.Count != 0 {
		t.Fatalf("a clean empty search is an ordinary empty result, got %+v, %v", res, err)
	}
}

// partialStatuses has one blocked and one answering provider.
var partialStatuses = []models.ProviderStatus{
	{ID: "google_flights", Name: "Google Flights (HEL-PRG)", Status: models.StatusRateLimited, Error: "HTTP 403 Forbidden"},
	{ID: "google_flights", Name: "Google Flights (AMS-PRG)", Status: models.StatusOK},
}

func directFlight() models.FlightResult {
	return models.FlightResult{Price: 120, Currency: "EUR", Legs: []models.FlightLeg{{
		DepartureAirport: models.AirportInfo{Code: "AMS"}, ArrivalAirport: models.AirportInfo{Code: "PRG"},
		DepartureTime: "2026-04-23T12:00", ArrivalTime: "2026-04-23T14:00",
	}}}
}

func partialFake(context.Context, []string, []string, string, flights.SearchOptions) (*models.FlightSearchResult, error) {
	return &models.FlightSearchResult{Success: true, Flights: []models.FlightResult{directFlight()}, Count: 1,
		ProviderStatuses: partialStatuses, Completeness: models.ComputeCompleteness(partialStatuses)}, nil
}

// MIK-8088: a partial answer keeps its failures whether or not results survive.
func TestSearchPartialResultKeepsFailures(t *testing.T) {
	req := Request{Origin: "home", Destination: "PRG", Date: "2026-04-23", TopN: 2, PreferencesOverride: mkPrefs()}
	res, err := Search(context.Background(), req, partialFake, nil)
	if err != nil || res.Count != 1 {
		t.Fatalf("got %+v, %v; want one bundle", res, err)
	}
	if res.Completeness.State != models.CompletenessPartial || !strings.Contains(res.PartialNote(), "Google Flights (HEL-PRG): blocked") {
		t.Fatalf("completeness=%+v note=%q, want partial naming the blocked provider", res.Completeness, res.PartialNote())
	}
}

func TestSearchPartialFilteredToZeroKeepsFailures(t *testing.T) {
	req := Request{Origin: "home", Destination: "PRG", Date: "2026-04-23", TopN: 2, PreferencesOverride: mkPrefs(), MinLayoverMinutes: 600}
	res, err := Search(context.Background(), req, partialFake, nil)
	if err != nil || res.Count != 0 || res.PreFilterCount != 1 {
		t.Fatalf("got %+v, %v; want zero bundles after filters", res, err)
	}
	if !strings.Contains(res.PartialNote(), "Google Flights (HEL-PRG): blocked") {
		t.Fatalf("note = %q, want the blocked provider named even though filters left nothing", res.PartialNote())
	}
}

// A failed search keeps its statuses on the error, even when the search did
// not fill in Completeness (the single-route all-fail path does not).
func TestSearchErrorKeepsProviderStatuses(t *testing.T) {
	failed := partialStatuses[:1]
	fake := func(context.Context, []string, []string, string, flights.SearchOptions) (*models.FlightSearchResult, error) {
		return &models.FlightSearchResult{ProviderStatuses: failed}, errors.New("all providers failed")
	}
	req := Request{Origin: "home", Destination: "PRG", Date: "2026-04-23", PreferencesOverride: mkPrefs()}
	_, err := Search(context.Background(), req, fake, nil)
	var serr *SearchError
	if !errors.As(err, &serr) || len(serr.ProviderStatuses) != 1 {
		t.Fatalf("err = %v, want a SearchError carrying the statuses", err)
	}
	if !strings.Contains(err.Error(), "Google Flights (HEL-PRG): blocked") {
		t.Fatalf("err = %q, want it to name the blocked provider", err)
	}
}

func TestLabelStatusesWithDate(t *testing.T) {
	got := LabelStatusesWithDate([]models.ProviderStatus{{ID: "kiwi"}, {ID: "google_flights", Name: "Google Flights"}}, "2026-10-17")
	if got[0].ID != "kiwi@2026-10-17" || got[0].Name != "kiwi (2026-10-17)" || got[1].Name != "Google Flights (2026-10-17)" {
		t.Fatalf("got %+v", got)
	}
}

// askedGoogle tries a search's Google page against a closed local port: true
// when the request was let out (refused connection), false when the one-page
// allowance answered "not asked" (MIK-11488 RT.7).
func askedGoogle(ctx context.Context, from, to, day string, o flights.SearchOptions) bool {
	_, err := flights.SearchGooglePage(ctx, batchexec.NewTestClient("http://127.0.0.1:1"), from, to, day, o)
	return err != nil && !strings.HasPrefix(err.Error(), "not asked")
}

// A trip search is one user action: the user's own route asks Google its
// page, and the hidden-city probe's searches (the direct baseline included)
// are priced by the other providers.
func TestTripSearchGivesThePageToTheUserRoute(t *testing.T) {
	type call struct {
		route string
		asked bool
	}
	var mu sync.Mutex
	var calls []call
	probe := func(ctx context.Context, origins, dests []string, day string, o flights.SearchOptions) (*models.FlightSearchResult, error) {
		asked := askedGoogle(ctx, origins[0], dests[0], day, o)
		mu.Lock()
		calls = append(calls, call{origins[0] + "-" + dests[0], asked})
		mu.Unlock()
		fare := models.FlightResult{Price: 500, Currency: "EUR", Legs: []models.FlightLeg{{Airline: "AY"}}}
		return &models.FlightSearchResult{Success: true, Count: 1, Flights: []models.FlightResult{fare}}, nil
	}
	// ARN sorts before HEL: the user's own airport must still be searched
	// first, since the multi-airport search gives the page to the first pair.
	prefs := mkPrefs()
	prefs.NearbyAirports["HEL"] = []string{"ARN"}
	req := Request{Origin: "HEL", Destination: "NRT", Date: "2026-06-15", HiddenCity: true, PreferencesOverride: prefs}
	_, _ = Search(t.Context(), req, probe, nil)
	if len(calls) < 2 {
		t.Fatalf("calls %v: want the user's search and the hidden-city probe", calls)
	}
	if !calls[0].asked || calls[0].route != "HEL-NRT" {
		t.Errorf("first call %+v: want the user's route HEL-NRT to ask Google", calls[0])
	}
	for _, c := range calls[1:] {
		if c.asked {
			t.Errorf("hidden-city search %s asked Google; want only the user's route", c.route)
		}
	}
}

// The hidden-city probe asks Google nothing even while the action's page is
// unspent: here the user's own search leaves Google alone, so only the
// probe's mark can keep its searches out.
func TestHiddenCityProbeAsksNoPageWhileThePageIsUnspent(t *testing.T) {
	var mu sync.Mutex
	first, asked := true, 0
	probe := func(ctx context.Context, origins, dests []string, day string, o flights.SearchOptions) (*models.FlightSearchResult, error) {
		mu.Lock()
		isFirst := first
		first = false
		mu.Unlock()
		if !isFirst && askedGoogle(ctx, origins[0], dests[0], day, o) {
			mu.Lock()
			asked++
			mu.Unlock()
		}
		fare := models.FlightResult{Price: 500, Currency: "EUR", Legs: []models.FlightLeg{{Airline: "AY"}}}
		return &models.FlightSearchResult{Success: true, Count: 1, Flights: []models.FlightResult{fare}}, nil
	}
	req := Request{Origin: "HEL", Destination: "NRT", Date: "2026-06-15", HiddenCity: true, PreferencesOverride: mkPrefs()}
	_, _ = Search(t.Context(), req, probe, nil)
	if asked != 0 {
		t.Fatalf("%d hidden-city searches asked Google; want none", asked)
	}
}

// A home airport saved in lower case is still the user's own and goes first.
func TestUserOriginFirstIgnoresCase(t *testing.T) {
	prefs := mkPrefs()
	prefs.HomeAirports = []string{"ams"}
	got := userOriginFirst([]string{"EIN", "ams"}, "home", prefs)
	if got[0] != "ams" {
		t.Fatalf("origins %v: want the home airport first", got)
	}
}

// Each Search call is its own action: a second search after the user's
// answer (the MCP relax flow) gets its own page, not "not asked".
func TestEachTripSearchIsItsOwnAction(t *testing.T) {
	var asked []bool
	probe := func(ctx context.Context, origins, dests []string, day string, o flights.SearchOptions) (*models.FlightSearchResult, error) {
		asked = append(asked, askedGoogle(ctx, origins[0], dests[0], day, o))
		return &models.FlightSearchResult{Success: true}, nil
	}
	req := Request{Origin: "HEL", Destination: "NRT", Date: "2026-06-15", PreferencesOverride: mkPrefs()}
	_, _ = Search(t.Context(), req, probe, nil)
	_, _ = Search(t.Context(), req, probe, nil)
	if len(asked) != 2 || !asked[0] || !asked[1] {
		t.Fatalf("two trip searches asked Google %v; want [true true]", asked)
	}
}
