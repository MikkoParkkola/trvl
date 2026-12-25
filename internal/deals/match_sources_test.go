package deals

import (
	"context"
	"sync/atomic"
	"testing"
	"time"
)

// The deals shown after a flight search come from the feeds alone: Google
// refuses its explore service to trvl, and a refused call right after a search
// is no use to anyone (MIK-11488). `trvl deals` still asks it.
func TestDealsAfterASearchDoNotAskGoogle(t *testing.T) {
	dealCache.Lock()
	dealCache.deals, dealCache.fetchedAt = nil, time.Time{}
	dealCache.Unlock()
	var asked atomic.Int32
	prev := fetchGoogleExploreFunc
	fetchGoogleExploreFunc = func(context.Context, []string) ([]Deal, error) {
		asked.Add(1)
		return nil, nil
	}
	defer func() { fetchGoogleExploreFunc = prev }()
	offline, cancel := context.WithCancel(context.Background())
	cancel()

	MatchDeals(offline, "HEL", "BCN")
	if n := asked.Load(); n != 0 {
		t.Errorf("Google was asked %d times after a flight search, want 0", n)
	}
	_, _ = FetchDeals(offline, AllSources, DealFilter{})
	if asked.Load() != 1 {
		t.Error("the deals command no longer asks Google")
	}
}
