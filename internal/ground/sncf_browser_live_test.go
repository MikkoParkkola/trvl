package ground

import (
	"context"
	"testing"
	"time"

	"github.com/MikkoParkkola/trvl/internal/testutil"
)

// TestLiveSNCFBrowserFetch drives the SNCF browser fallback against
// sncf-connect.com (opt-in: TRVL_TEST_LIVE_INTEGRATIONS=1, needs Chrome). With
// the in-page fetch awaited (#739) it must return a decoded BFF answer; when
// every path fails, the warning log names each path's HTTP status.
func TestLiveSNCFBrowserFetch(t *testing.T) {
	testutil.RequireLiveIntegration(t)
	from, ok := LookupSNCFStation("Paris")
	if !ok {
		t.Fatal("no SNCF station for Paris")
	}
	to, ok := LookupSNCFStation("Lyon")
	if !ok {
		t.Fatal("no SNCF station for Lyon")
	}
	date := time.Now().AddDate(0, 0, 14).Format("2006-01-02")
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()

	responses, key, err := chromedpSNCFResponses(ctx, buildSNCFBookingURL(from.Code, to.Code, date), from, to, date)
	testutil.SkipIfTransient(t, err)
	if err != nil {
		t.Fatalf("browser run: %v", err)
	}
	t.Logf("x-bff-key captured: %v", key != "")
	if len(responses) == 0 {
		t.Fatal("no decoded BFF answer; see the 'every BFF fetch failed' warning for per-path statuses")
	}
	t.Logf("decoded %d BFF answers", len(responses))
}
