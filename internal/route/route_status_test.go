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
