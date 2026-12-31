package destinations

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/MikkoParkkola/trvl/internal/models"
)

// StartEnrich must never call the network for a blank location: that keeps
// enrichment additive and free on the default paths.
func TestStartEnrich_BlankLocationReturnsNil(t *testing.T) {
	for _, loc := range []string{"", "   ", "\t"} {
		wait, stop := StartEnrich(context.Background(), loc, models.DateRange{}, func(context.Context, string, models.DateRange) (*models.DestinationInfo, error) {
			t.Errorf("location %q was looked up", loc)
			return nil, nil
		})
		if got := wait(); got != nil {
			t.Errorf("location %q: expected nil, got %+v", loc, got)
		}
		stop()
	}
}

// A failed lookup must not fail the search, and must say so in the open: a
// placeholder with a Note and no data, never a silently missing section.
func TestStartEnrich_PlaceholderWithNoteOnFailure(t *testing.T) {
	wait, stop := StartEnrich(context.Background(), "Paris", models.DateRange{}, func(context.Context, string, models.DateRange) (*models.DestinationInfo, error) {
		return nil, errors.New("down")
	})
	defer stop()
	got := wait()
	if got == nil || got.Note != "Destination info unavailable right now." || got.Location != "Paris" {
		t.Fatalf("expected a placeholder with the unavailable note, got %+v", got)
	}
	if got.Weather.Current.Description != "" || len(got.Holidays) != 0 {
		t.Errorf("the placeholder must carry no data: %+v", got)
	}
	if again := wait(); again != got {
		t.Error("a second read looked the facts up again")
	}
}

// The lookup runs before anyone waits for it, has a deadline, and ends when it
// is no longer wanted.
func TestStartEnrich_RunsAtOnceAndStops(t *testing.T) {
	begun, ended := make(chan bool, 1), make(chan error, 1)
	_, stop := StartEnrich(context.Background(), "Paris", models.DateRange{}, func(ctx context.Context, _ string, _ models.DateRange) (*models.DestinationInfo, error) {
		_, limited := ctx.Deadline()
		begun <- limited
		<-ctx.Done()
		ended <- ctx.Err()
		return nil, ctx.Err()
	})
	select {
	case limited := <-begun:
		if !limited {
			t.Error("the lookup has no deadline")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the lookup waited to be asked")
	}
	stop()
	select {
	case err := <-ended:
		if !errors.Is(err, context.Canceled) {
			t.Errorf("ended with %v, want cancelled", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the lookup went on after stop")
	}
}
