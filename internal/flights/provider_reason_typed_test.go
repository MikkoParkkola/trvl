package flights

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/MikkoParkkola/trvl/internal/batchexec"
	"github.com/MikkoParkkola/trvl/internal/models"
)

// MIK-11488 row 1.5: the Google Flights provider status states its reason
// from the error's type, in the raw Reason field, so the reason no longer
// depends on the words of the message.

func googleStatusOf(t *testing.T, res *models.FlightSearchResult) models.ProviderStatus {
	t.Helper()
	if res == nil {
		t.Fatal("search returned no result")
	}
	for _, st := range res.ProviderStatuses {
		if st.ID == "google_flights" {
			return st
		}
	}
	t.Fatalf("no google_flights status in %+v", res.ProviderStatuses)
	return models.ProviderStatus{}
}

func TestGoogleStatusCarriesTypedReason(t *testing.T) {
	g := &countingGoogle{}
	client := batchexec.NewTestClient(g.server(t, status9Body).URL)
	opts := SearchOptions{Adults: 1, ProviderTimeout: 3 * time.Second, afklmNewProvider: noAFKLM}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	// A refused results page (MIK-11488: the page replaced the RPC).
	res, _ := SearchFlightsWithClient(WithGoogleGrant(ctx), client, "MEL", "LST", "2027-04-08", opts)
	if st := googleStatusOf(t, res); st.Reason != models.ReasonBlocked {
		t.Fatalf("refused page: raw Reason = %q, want %q (error %q)", st.Reason, models.ReasonBlocked, st.Error)
	}

	// The same client is now paused: the next search is not sent.
	before := g.shopping.Load()
	res, _ = SearchFlightsWithClient(WithGoogleGrant(ctx), client, "MEL", "LST", "2027-04-09", opts)
	if st := googleStatusOf(t, res); st.Reason != models.ReasonBlocked {
		t.Fatalf("not-asked skip: raw Reason = %q, want %q (error %q)", st.Reason, models.ReasonBlocked, st.Error)
	}
	if got := g.shopping.Load() - before; got != 0 {
		t.Fatalf("Google Flights requests during the pause = %d, want 0", got)
	}
}

// The reason comes from the type: a refusal reworded so that no class word
// remains still reads blocked, while its text alone would read other.
func TestGoogleBlockedReasonSurvivesRewording(t *testing.T) {
	err := googleBlockedError{msg: "google flights turned the request away"}
	if got := models.ClassifyProviderReason(err.Error()); got != models.ReasonOther {
		t.Fatalf("precondition: the reworded text must classify as other, got %q", got)
	}
	if got := models.ReasonOf(fmt.Errorf("search: %w", err)); got != models.ReasonBlocked {
		t.Fatalf("ReasonOf(wrapped reworded refusal) = %q, want blocked", got)
	}
}
