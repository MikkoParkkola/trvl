package flights

import (
	"context"
	"testing"
	"time"

	"github.com/MikkoParkkola/trvl/internal/batchexec"
	"github.com/MikkoParkkola/trvl/internal/models"
)

// A return search asks its sources at the same time: here each waits until
// all three stubbed ones have been asked.
func TestRoundTrip_AsksItsSourcesAtTheSameTime(t *testing.T) {
	savedLeg, savedNative := searchLeg, searchSkiplaggedNativeRT
	t.Cleanup(func() { searchLeg, searchSkiplaggedNativeRT = savedLeg, savedNative })

	asked := make(chan struct{}, 3)
	all := make(chan struct{})
	go func() {
		for range 3 {
			<-asked
		}
		close(all)
	}()
	wait := func(who string) {
		asked <- struct{}{}
		select {
		case <-all:
		case <-time.After(5 * time.Second):
			t.Errorf("%s was asked before another source was", who)
		}
	}
	searchLeg = func(_ context.Context, _ *batchexec.Client, from, _, _ string, _ SearchOptions) (*models.FlightSearchResult, error) {
		wait("the leg from " + from)
		return &models.FlightSearchResult{Success: true}, nil
	}
	searchSkiplaggedNativeRT = func(context.Context, *batchexec.Client, string, string, string, string, SearchOptions, string) ([]models.FlightResult, []models.ProviderStatus) {
		wait("Skiplagged")
		return nil, nil
	}
	client := batchexec.NewTestClient("http://127.0.0.1:1")
	_, _ = searchRoundTripComposed(context.Background(), client, "HEL", "BCN", "2027-05-01", SearchOptions{ReturnDate: "2027-05-08", suppressAFKLM: true})
}

func TestTogether_RaisesACrashInTheCaller(t *testing.T) {
	ran := false
	defer func() {
		if r := recover(); r != "bad answer" {
			t.Errorf("recovered %v", r)
		}
		if !ran {
			t.Error("the other search did not end")
		}
	}()
	together(func() { panic("bad answer") }, func() { ran = true })
}
