package route

import (
	"context"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/ground"
	"github.com/MikkoParkkola/trvl/internal/models"
)

// groundStub answers every ground leg search with the given result and error.
type groundStubFn = func(context.Context, string, string, string, ground.SearchOptions) (*models.GroundSearchResult, error)

func groundStub(res *models.GroundSearchResult, err error) groundStubFn {
	return func(context.Context, string, string, string, ground.SearchOptions) (*models.GroundSearchResult, error) {
		return res, err
	}
}

func TestMergeKeepsTheBetterExplainedStatusInEitherOrder(t *testing.T) {
	hinted := models.ProviderStatus{ID: "db", Status: models.StatusFailed, Error: "a", FixHint: "retry later"}
	louder := models.ProviderStatus{ID: "db", Status: models.StatusFailed, Error: "zzz"}
	for _, in := range [][]models.ProviderStatus{{hinted, louder}, {louder, hinted}} {
		if got := mergeRouteStatuses(in); got[0].FixHint != "retry later" {
			t.Errorf("merge(%v) = %+v, want the status with a fix hint", in, got)
		}
	}
}

func TestErroredLegStatuses_AccountsForTheError(t *testing.T) {
	answered := []models.ProviderStatus{{ID: "kiwi", Status: models.StatusCheckedHit}}
	got := erroredLegStatuses("flights", answered, context.DeadlineExceeded)
	if len(got) != 2 || got[1].ID != "flights" || got[1].Status != models.StatusTimeout {
		t.Errorf("error hidden behind statuses that all answered: %+v", got)
	}
	failing := []models.ProviderStatus{{ID: "kiwi", Status: models.StatusFailed}}
	if got := erroredLegStatuses("flights", failing, context.DeadlineExceeded); len(got) != 1 {
		t.Errorf("a failing status already explains the error, got %+v", got)
	}
}

func TestGroundLegWithEveryRouteAvoided_ReportsAStatus(t *testing.T) {
	withSearchMocks(t, nil, groundStub(&models.GroundSearchResult{
		Success: true,
		Routes:  []models.GroundRoute{{Type: "bus", Price: 10}},
	}, nil), nil)
	legs, got := searchGroundLeg(context.Background(), Hub{City: "Prague"}, Hub{City: "Vienna"}, "2027-01-21", Options{Avoid: "bus"})
	if len(legs) != 0 || len(got) == 0 {
		t.Fatalf("every route avoided: legs=%d statuses=%+v", len(legs), got)
	}
}
