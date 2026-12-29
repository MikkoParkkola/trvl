package flights

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/MikkoParkkola/trvl/internal/batchexec"
	"github.com/MikkoParkkola/trvl/internal/models"
	"github.com/MikkoParkkola/trvl/internal/searchctx"
)

func TestNearbyDayFares_OneSearchForAllDays(t *testing.T) {
	k := serveKiwiWeeks(t, allDays())
	rows := NearbyDayFares(t.Context(), DefaultClient(), "ams", "LIS", "2027-02-11", SearchOptions{Adults: 1, DepartBefore: "12:00"})
	if !slices.Equal(k.asked, []string{"2027-02-11 +-3"}) {
		t.Errorf("asked %v", k.asked)
	}
	days := map[string]bool{}
	for _, f := range rows {
		day, clock, _ := strings.Cut(f.Legs[0].DepartureTime, "T")
		days[day] = true
		if clock > "12:00" {
			t.Errorf("a flight outside the asked hours: %s", f.Legs[0].DepartureTime)
		}
	}
	if len(days) != 7 {
		t.Errorf("days %v, want 7", days)
	}

	k.asked = nil
	if rows := NearbyDayFares(t.Context(), DefaultClient(), "AMS", "LIS", "2027-02-11", SearchOptions{CheckedBags: 1}); rows != nil || k.asked != nil {
		t.Errorf("Kiwi cannot hold a bag, yet asked %v and got %d rows", k.asked, len(rows))
	}
}

func TestNearbyDayFares_ReturnKeepsTheDaysAway(t *testing.T) {
	k := serveKiwiWeeks(t, func(_ context.Context, day time.Time, _, _ int) (string, int) {
		trip := func(away, price int) string {
			out := kiwiFare(day, "08:00:00", price)
			back := strings.ReplaceAll(kiwiFare(day.AddDate(0, 0, away), "18:00:00", price), `"AMS"`, `"x"`)
			back = strings.ReplaceAll(strings.ReplaceAll(back, `"LIS"`, `"AMS"`), `"x"`, `"LIS"`)
			_, back, _ = strings.Cut(back, `"outbound":`)
			return strings.TrimSuffix(out, "}") + `,"inbound":` + back
		}
		return kiwiReply(trip(6, 80), trip(7, 100)), http.StatusOK
	})
	rows := NearbyDayFares(t.Context(), DefaultClient(), "AMS", "LIS", "2027-02-11", SearchOptions{Adults: 1, ReturnDate: "2027-02-18", MaxStops: models.NonStop})
	if len(rows) != 1 || rows[0].Price != 100 {
		t.Errorf("rows %+v, want the 7-day trip alone", rows)
	}
	if !slices.Equal(k.asked, []string{"2027-02-08 +-0"}) {
		t.Errorf("asked %v", k.asked)
	}
}

// The nearby days are asked while the search runs, not after it: here the
// search's own legs wait until they were.
func TestNearbyDays_AskedWhileTheSearchRuns(t *testing.T) {
	savedLeg, savedNative, savedAsk := searchLeg, searchSkiplaggedNativeRT, askNearbyDays
	t.Cleanup(func() { searchLeg, searchSkiplaggedNativeRT, askNearbyDays = savedLeg, savedNative, savedAsk })
	withStubComposer(t, func(context.Context, HackComposeRequest) *models.HackSaving { return nil })
	asked, ended := make(chan struct{}), make(chan struct{})
	askNearbyDays = func(ctx context.Context, _ *batchexec.Client, _, _, _ string, _ SearchOptions) []models.FlightResult {
		close(asked)
		<-ctx.Done()
		close(ended)
		return nil
	}
	searchLeg = func(context.Context, *batchexec.Client, string, string, string, SearchOptions) (*models.FlightSearchResult, error) {
		select {
		case <-asked:
		case <-time.After(5 * time.Second):
			t.Error("the nearby days were not asked during the search")
		}
		return &models.FlightSearchResult{Success: true}, nil
	}
	searchSkiplaggedNativeRT = func(context.Context, *batchexec.Client, string, string, string, string, SearchOptions, string) ([]models.FlightResult, []models.ProviderStatus) {
		return nil, nil
	}
	client := batchexec.NewTestClient("http://127.0.0.1:1")
	_, _ = searchRoundTripComposed(savingsAsked(), client, "HEL", "BCN", "2027-05-01", SearchOptions{ReturnDate: "2027-05-08", suppressAFKLM: true})
	select {
	case <-ended:
	case <-time.After(5 * time.Second):
		t.Error("the question outlived the search")
	}
}

func TestNearbyDays_ReachTheSavingsAndOnlyWhenWanted(t *testing.T) {
	savedAsk := askNearbyDays
	t.Cleanup(func() { askNearbyDays = savedAsk })
	asks := 0
	askNearbyDays = func(context.Context, *batchexec.Client, string, string, string, SearchOptions) []models.FlightResult {
		asks++
		return []models.FlightResult{{Price: 42}}
	}
	var got []models.FlightResult
	withStubComposer(t, func(ctx context.Context, req HackComposeRequest) *models.HackSaving {
		got = req.NearbyDays(ctx)
		return nil
	})
	ctx, stop := withNearbyDays(savingsAsked(), nil, "HEL", "AMS", "2026-12-01", SearchOptions{})
	defer stop()
	attachFlightHackSaving(ctx, okFlightResult(), "HEL", "AMS", "2026-12-01", SearchOptions{})
	if len(got) != 1 || got[0].Price != 42 {
		t.Errorf("the savings got %+v", got)
	}
	for name, off := range map[string]context.Context{
		"not wanted":     context.Background(),
		"inside savings": searchctx.StartSavingsPass(savingsAsked()),
	} {
		_, stop := withNearbyDays(off, nil, "HEL", "AMS", "2026-12-01", SearchOptions{})
		stop()
		if asks != 1 {
			t.Errorf("%s: asked anyway", name)
		}
	}
}
