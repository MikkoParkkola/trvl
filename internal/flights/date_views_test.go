package flights

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/batchexec"
	"github.com/MikkoParkkola/trvl/internal/models"
	"github.com/MikkoParkkola/trvl/internal/netguard"
)

// MIK-11523: the date views and the gated Google RPCs.

// DATES.1: the default date search (SearchCalendar, reached by `trvl dates`,
// the MCP dates tool, the trip optimizer and smart dates) is the per-day
// sweep: it never calls the gated calendar RPC, and its days skip Google.
func TestDefaultDateSearchIsTheSweep(t *testing.T) {
	dials := noNetwork(t)
	marked, days := sweepDays(t)
	res, err := SearchCalendar(context.Background(), "HEL", "BCN", CalendarOptions{FromDate: "2027-03-01", ToDate: "2027-03-03"})
	if err != nil || !res.Success {
		t.Fatalf("default date search failed: %+v, err %v", res, err)
	}
	if n := dials.Load(); n != 0 {
		t.Fatalf("default date search opened %d Google connections, want 0", n)
	}
	if days.Load() != 3 || marked.Load() != 3 || res.Note != dateSweepNote {
		t.Fatalf("default date search: %d of %d days swept with the marker, note %q; want the sweep", marked.Load(), days.Load(), res.Note)
	}
}

// DATES.5: --legacy and the default give the same result.
func TestLegacyDateSearchEqualsTheDefault(t *testing.T) {
	noNetwork(t)
	_, _ = sweepDays(t)
	def, err := SearchCalendar(context.Background(), "HEL", "BCN", CalendarOptions{FromDate: "2027-03-01", ToDate: "2027-03-02"})
	if err != nil {
		t.Fatalf("default date search: %v", err)
	}
	leg, err := SearchDates(context.Background(), "HEL", "BCN", DateSearchOptions{FromDate: "2027-03-01", ToDate: "2027-03-02"})
	if err != nil {
		t.Fatalf("legacy date search: %v", err)
	}
	if def.Count != leg.Count || def.Success != leg.Success || def.Note != leg.Note {
		t.Fatalf("default %+v and legacy %+v differ", def, leg)
	}
}

// noNetwork routes every Google dial to a loopback proxy that refuses each
// tunnel and counts it, so a date-view test never reaches Google and can
// assert that nothing tried to. Both Google dials read the proxy environment
// on each call (batchexec dialRaw).
func noNetwork(t *testing.T) (dials *atomic.Int32) {
	t.Helper()
	dials = new(atomic.Int32)
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		dials.Add(1)
		w.WriteHeader(http.StatusForbidden)
	}))
	t.Cleanup(proxy.Close)
	for _, k := range []string{"HTTPS_PROXY", "https_proxy", "HTTP_PROXY", "http_proxy"} {
		t.Setenv(k, proxy.URL)
	}
	for _, k := range []string{"NO_PROXY", "no_proxy", netguard.AllowLocalEnv} {
		t.Setenv(k, "")
	}
	t.Setenv(netguard.AllowPrivateProxyEnv, "1")
	return dials
}

// stubSweepDays answers each day from answer and counts the days.
func stubSweepDays(t *testing.T, answer func(ctx context.Context, date string) *models.FlightSearchResult) {
	t.Helper()
	prev := searchDateFlights
	t.Cleanup(func() { searchDateFlights = prev })
	searchDateFlights = func(ctx context.Context, _ *batchexec.Client, _, _, date string, _ SearchOptions) (*models.FlightSearchResult, error) {
		return answer(ctx, date), nil
	}
}
