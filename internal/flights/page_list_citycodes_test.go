package flights

import (
	"context"
	"sync"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/models"
)

// Every typed code on one side is a city code (LON,PAR to BCN): no list page
// can be built, so the search is PR 1044's, where the first pair gets
// Google's page and the other pairs say why not (lead's ruling, 2026-12-23).
func TestCityCodesOnlyKeepTheFirstPairPage(t *testing.T) {
	var mu sync.Mutex
	eligible, onList := map[string]bool{}, false
	perPair := func(ctx context.Context, from, to, date string, opts SearchOptions) (*models.FlightSearchResult, error) {
		mu.Lock()
		defer mu.Unlock()
		eligible[from+"-"+to] = googleEligible(ctx)
		if listPageOf(ctx) != nil {
			onList = true
		}
		return &models.FlightSearchResult{Success: true}, nil
	}
	_, _ = SearchAirportList(WithGoogleGrant(t.Context()), []string{"LON", "PAR"}, []string{"BCN"}, "2027-02-10", SearchOptions{SearchOverride: perPair})
	if !eligible["LON-BCN"] || eligible["PAR-BCN"] || len(eligible) != 2 {
		t.Fatalf("Google eligibility per pair %v, want only the first pair LON-BCN", eligible)
	}
	if onList {
		t.Errorf("a pair read a list page although none was sent")
	}
}
