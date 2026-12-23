package flights

import (
	"context"
	"fmt"
	"net/http"
	"sync/atomic"
	"testing"
	"time"

	"github.com/MikkoParkkola/trvl/internal/batchexec"
	"github.com/MikkoParkkola/trvl/internal/models"
	"github.com/MikkoParkkola/trvl/internal/testutil"
)

// probeThrottle remembers that Google throttled this probe run. Once one call
// is refused, the client sits in a ~15 minute cooldown and every further call
// would fail with "cooling down", so later subtests skip immediately instead of
// adding more requests from an already-throttled runner IP (trvl#720).
type probeThrottle struct{ hit atomic.Bool }

// skipIfThrottled skips t when an earlier call in this run was throttled.
func (p *probeThrottle) skipIfThrottled(t *testing.T) {
	t.Helper()
	if p.hit.Load() {
		t.Skip("skipping: Google throttled an earlier call in this probe run (not a regression)")
	}
}

// check records and skips on transient errors; a nil or real error falls
// through to the caller's own assertions.
func (p *probeThrottle) check(t testing.TB, err error) {
	t.Helper()
	if testutil.IsTransientProbeErr(err) {
		p.hit.Store(true)
		t.Skipf("skipping: transient provider noise (not a regression): %v", err)
	}
}

// checkResponse classifies one raw Google call: throttling skips (a transient
// error, an HTTP 429, or a 200 quota body, which the raw client returns with a
// nil error), and any other error or unexpected status fails t (#737). HTTP
// 400 is left to the caller: exploratory shapes expect it.
func (p *probeThrottle) checkResponse(t testing.TB, status int, body []byte, err error) {
	t.Helper()
	if err == nil && googleThrottled(status, body) {
		err = fmt.Errorf("HTTP %d: rate limited (Google quota refusal)", status)
	}
	if code, ok := batchexec.WrbStatus(body); err == nil && status == http.StatusOK && ok && code > 0 {
		// A 200 carrying a wrb.fr status (9: Google turns automated searches
		// away) is a refusal, not an empty answer: read it the way the product
		// does, so it skips as transient and never passes as "0 flights".
		err = googleWrbError(code)
	}
	if err == nil && status >= 500 {
		// The client already retried; one server error skips this call only,
		// without marking the run throttled for the probes after it.
		t.Skipf("skipping: transient provider noise (not a regression): HTTP %d", status)
	}
	if err == nil && status != http.StatusOK && status != http.StatusBadRequest {
		// An edge block (403) reads as transient like everywhere else in the
		// probes; any other status fails below.
		err = fmt.Errorf("unexpected HTTP %d", status)
	}
	p.check(t, err)
	if err != nil {
		t.Fatalf("request failed: %v", err)
	}
}

// googleThrottled mirrors the client's stop rule (batchexec shouldStopGoogle, kept
// unexported); TestCheckResponseClassifiesThrottling pins the two cases:
// a 429, or a 200 whose body is a quota refusal.
func googleThrottled(status int, body []byte) bool {
	return status == http.StatusTooManyRequests || (status == http.StatusOK && batchexec.QuotaRefusal(status, body))
}

// probeBaseline runs the production-path sanity search with one jittered retry
// on throttling, skipping the test when Google is still throttling or the search
// is partial or blocked with nothing found, and failing it on a real error or an
// empty result from a complete search.
func (p *probeThrottle) probeBaseline(t *testing.T, client *batchexec.Client, origin, dest, date string, opts SearchOptions) int {
	t.Helper()
	p.skipIfThrottled(t)
	var count int
	var completeness models.Completeness
	err := testutil.RetryTransient(t, func() error {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		res, err := SearchFlightsWithClient(WithGoogleGrant(ctx), client, origin, dest, date, opts)
		if err == nil {
			count = res.Count
			completeness = res.Completeness
		}
		return err
	})
	p.check(t, err)
	if err != nil {
		t.Fatalf("baseline search %s->%s failed: %v", origin, dest, err)
	}
	if count == 0 {
		testutil.SkipIfNotComplete(t, completeness)
		t.Fatalf("baseline %s->%s returned 0 flights -- route/date unusable", origin, dest)
	}
	t.Logf("Baseline %s->%s (SearchFlightsWithClient): %d flights", origin, dest, count)
	return count
}
