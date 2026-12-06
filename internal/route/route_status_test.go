package route

import (
	"context"
	"strings"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/flights"
	"github.com/MikkoParkkola/trvl/internal/ground"
	"github.com/MikkoParkkola/trvl/internal/models"
)

// MIK-11043: an empty route result must say which providers failed instead of
// only "no routes matched".
func TestSearchRoute_EmptyResultNamesFailedProviders(t *testing.T) {
	withSearchMocks(t,
		func(context.Context, string, string, string, flights.SearchOptions) (*models.FlightSearchResult, error) {
			return nil, context.DeadlineExceeded
		},
		func(context.Context, string, string, string, ground.SearchOptions) (*models.GroundSearchResult, error) {
			return &models.GroundSearchResult{
				Success: true,
				ProviderStatuses: []models.ProviderStatus{
					{ID: "flixbus", Name: "FlixBus", Status: models.StatusCheckedNoHit},
					{ID: "db", Name: "Deutsche Bahn", Status: models.StatusFailed, Error: "HTTP 503"},
				},
			}, nil
		},
		nil,
	)

	res, err := SearchRoute(context.Background(), "AMS", "PRG", "2027-01-21", Options{})
	if err != nil {
		t.Fatal(err)
	}
	if res.Success || res.Count != 0 {
		t.Fatalf("want an empty result, got success=%v count=%d", res.Success, res.Count)
	}
	byID := map[string]string{}
	for _, s := range res.ProviderStatuses {
		byID[s.ID] = s.Status
	}
	if byID["flixbus"] != models.StatusCheckedNoHit || byID["db"] != models.StatusFailed || byID["flights"] != models.StatusTimeout {
		t.Fatalf("provider statuses = %v", byID)
	}
	missing := strings.Join(res.Completeness.Missing, ",")
	if !strings.Contains(missing, "db") || !strings.Contains(missing, "flights") {
		t.Errorf("completeness.missing = %q, want db and flights", missing)
	}
	if res.Completeness.State == models.CompletenessComplete {
		t.Errorf("completeness state = complete for a result with failed providers")
	}
	for _, id := range []string{"db", "flights"} {
		if !strings.Contains(res.Error, id) {
			t.Errorf("error %q does not name %s", res.Error, id)
		}
	}
}

func TestSearchFlightLeg_KeepsStatusesAndSkipsUnpriced(t *testing.T) {
	sts := []models.ProviderStatus{{ID: "google_flights", Status: models.StatusRateLimited}}
	withSearchMocks(t,
		func(context.Context, string, string, string, flights.SearchOptions) (*models.FlightSearchResult, error) {
			return &models.FlightSearchResult{ProviderStatuses: sts}, context.DeadlineExceeded
		}, nil, nil)
	legs, got := searchFlightLeg(context.Background(), Hub{City: "A", Airports: []string{"AMS"}}, Hub{City: "B", Airports: []string{"CPH"}}, "2027-01-21", Options{})
	if len(legs) != 0 || len(got) != 1 || got[0].ID != "google_flights" {
		t.Fatalf("errored search with statuses: legs=%d statuses=%+v", len(legs), got)
	}

	withSearchMocks(t,
		func(context.Context, string, string, string, flights.SearchOptions) (*models.FlightSearchResult, error) {
			return &models.FlightSearchResult{Success: true, Flights: []models.FlightResult{
				{Price: 0, PriceProvenance: models.PriceUnavailable},
				{Price: 120, Currency: "EUR"},
			}}, nil
		}, nil, nil)
	legs, _ = searchFlightLeg(context.Background(), Hub{City: "A", Airports: []string{"AMS"}}, Hub{City: "B", Airports: []string{"CPH"}}, "2027-01-21", Options{})
	if len(legs) != 1 || legs[0].Price != 120 {
		t.Fatalf("unpriced flight used as a route leg: %+v", legs)
	}
}

func TestLegStatuses_EmptyLegIsNeverSilent(t *testing.T) {
	if got := legStatuses("ground", nil, ""); len(got) != 1 || got[0].Status != models.StatusCheckedNoHit {
		t.Errorf("empty leg without error = %+v", got)
	}
	if got := legStatuses("ground", nil, "upstream timed out"); len(got) != 1 || got[0].Status != models.StatusTimeout {
		t.Errorf("empty leg with error = %+v", got)
	}
}

func TestMergeRouteStatuses_IndependentOfArrivalOrder(t *testing.T) {
	a := models.ProviderStatus{ID: "db", Status: models.StatusSkipped}
	b := models.ProviderStatus{ID: "db", Status: models.StatusTimeout}
	for _, in := range [][]models.ProviderStatus{{a, b}, {b, a}} {
		if got := mergeRouteStatuses(in); len(got) != 1 || got[0].Status != models.StatusTimeout {
			t.Errorf("merge(%v) = %+v, want timeout", in, got)
		}
	}
}

func TestMergeRouteStatuses_KeepsWorstPerProvider(t *testing.T) {
	got := mergeRouteStatuses([]models.ProviderStatus{
		{ID: "db", Status: models.StatusCheckedHit},
		{ID: "db", Status: models.StatusTimeout},
		{ID: "flixbus", Status: models.StatusOK},
		{ID: "db", Status: models.StatusOK},
	})
	if len(got) != 2 || got[0].ID != "db" || got[0].Status != models.StatusTimeout || got[1].ID != "flixbus" {
		t.Fatalf("merged = %+v", got)
	}
}
