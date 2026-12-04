package ground

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/MikkoParkkola/trvl/internal/testutil"
	"github.com/chromedp/chromedp"
)

// TestLiveSNCFStillBlocked is the canary for #884 (opt-in:
// TRVL_TEST_LIVE_INTEGRATIONS=1, needs Chrome). SNCF Connect's only search
// endpoint answered headless Chrome with a DataDome block on 2026-12-04, so
// ground search no longer queries SNCF. The probe uses the transport trvl used:
// an in-page fetch from sncf-connect.com in headless Chrome. Any other answer
// fails the test as a change to re-check, never as proof SNCF is usable again:
// trvl has no parser for this endpoint.
func TestLiveSNCFStillBlocked(t *testing.T) {
	testutil.RequireLiveIntegration(t)
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	taskCtx, cancelTask, err := newBrowserScraperContext(ctx)
	testutil.SkipIfTransient(t, err)
	if err != nil {
		t.Fatalf("browser: %v", err)
	}
	defer cancelTask()

	const probe = `(async () => {
const r = await fetch("/bff/api/v1/itineraries", {method: "POST", headers: {"Content-Type": "application/json", "Accept": "application/json"}, body: "{}"});
return r.status + " " + (await r.text()).slice(0, 300);
})()`
	var got string
	actions := append(browserBaseActions(),
		chromedp.Navigate("https://www.sncf-connect.com/en-en"),
		chromedp.Sleep(4*time.Second),
		chromedp.Func(func(ctx context.Context, tg *chromedp.Target) error {
			var e error
			got, e = chromedp.Evaluate[string](probe, chromedp.EvalAwaitPromise)(ctx, tg)
			return e
		}),
	)
	err = chromedp.Do(taskCtx, actions...)
	testutil.SkipIfTransient(t, err)
	if err != nil {
		t.Fatalf("browser run: %v", err)
	}
	if !strings.HasPrefix(got, "403 ") || !strings.Contains(got, "captcha-delivery.com") {
		t.Fatalf("SNCF's answer changed (%.120q): re-check whether a keyless route exists before re-enabling SNCF (#884)", got)
	}
}
