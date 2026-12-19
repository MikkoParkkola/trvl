package flights

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/batchexec"
	"github.com/MikkoParkkola/trvl/internal/models"
	"github.com/MikkoParkkola/trvl/internal/testutil"
)

// MIK-11488: Google refuses automated flight searches (wrb.fr status 9 or 13,
// HTTP 403) and serves a person's browser. Those answers read "blocked": no
// quota, rate-limit or cooldown wording, and none of the shared sentinel's
// "rate-limited or temporarily unavailable" text. The typed chain stays, so
// retry status, probe skips and the round-trip soft degrade keep working.
func TestGoogleFlightsRefusalsReadBlocked(t *testing.T) {
	skip := googleRequestError(fmt.Errorf("%w; retry after 14:32:05 CET (in 812s)", batchexec.ErrRefused))
	cases := map[string]error{
		"code 9":        googleWrbError(9),
		"code 13":       googleWrbError(13),
		"HTTP 403":      googleUpstreamStatusError(403),
		"cooldown skip": skip,
		"calendar skip": calendarGoogleStop(fmt.Errorf("%w; retry after 14:32:05 CET (in 812s)", batchexec.ErrRefused)),
	}
	banned := []string{"quota", "cooldown", "cooling down", "rate-limited", "rate limited", "temporarily unavailable"}
	for name, err := range cases {
		msg := err.Error()
		if !strings.Contains(msg, "blocked") {
			t.Errorf("%s: %q does not say blocked", name, msg)
		}
		for _, b := range banned {
			if strings.Contains(strings.ToLower(msg), b) {
				t.Errorf("%s: %q contains %q", name, msg, b)
			}
		}
		if !errors.Is(err, models.ErrRateLimited) {
			t.Errorf("%s: %v lost models.ErrRateLimited", name, err)
		}
		if got := models.ClassifyProviderReason(msg); got != models.ReasonBlocked {
			t.Errorf("%s: reason = %q, want blocked", name, got)
		}
		if got := models.ClassifyProviderError(err); got != models.StatusRateLimited {
			t.Errorf("%s: status = %q, want rate_limited (retryable)", name, got)
		}
		// Text alone, without the typed chain, must still read as transient.
		if !testutil.IsTransientMsg(msg) {
			t.Errorf("%s: %q not transient by text", name, msg)
		}
	}
	if !errors.Is(skip, batchexec.ErrRefused) {
		t.Errorf("cooldown skip lost batchexec.ErrRefused: %v", skip)
	}
	if !strings.Contains(skip.Error(), "retry after 14:32:05 CET (in 812s)") {
		t.Errorf("cooldown skip lost its retry clock: %q", skip)
	}
}

// Status 9 through the real request path (the status-13 twin lives in
// google_refusal_test.go): one upstream call, reported as blocked.
func TestSearchGoogleFlights_Code9ReadsBlocked(t *testing.T) {
	const body = ")]}'\n\n[[\"wrb.fr\",null,null,null,null,[9]],[\"di\",34]]"
	var hits atomic.Int32
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(body))
	}))
	defer ts.Close()

	client := batchexec.NewTestClient(ts.URL)
	opts := SearchOptions{Adults: 1, Currency: "EUR"}
	res, err := searchGoogleFlightsWithClient(context.Background(), client, "MEL", "LST", "2027-04-08", opts)
	if !errors.Is(err, models.ErrRateLimited) {
		t.Fatalf("err = %v, want rate limited in the chain", err)
	}
	if !strings.Contains(err.Error(), "blocked the request (code 9)") {
		t.Fatalf("err = %q, want it to name the block and the code", err)
	}
	if res == nil || models.ClassifyProviderReason(res.Error) != models.ReasonBlocked {
		t.Fatalf("result error %v does not read blocked", res)
	}
	if hits.Load() != 1 {
		t.Fatalf("upstream calls = %d, want 1 (a refusal is not retried)", hits.Load())
	}
}
