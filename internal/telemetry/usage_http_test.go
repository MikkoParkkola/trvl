package telemetry

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

func TestUsageSendNeverFollowsARedirect(t *testing.T) {
	for _, code := range []int{http.StatusMovedPermanently, http.StatusFound, http.StatusTemporaryRedirect, http.StatusPermanentRedirect} {
		t.Run(http.StatusText(code), func(t *testing.T) {
			var landed atomic.Int32
			target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				landed.Add(1)
				w.WriteHeader(http.StatusOK) // a GET that lands here would read as an acknowledgement
			}))
			defer target.Close()
			source := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				http.Redirect(w, req, target.URL, code)
			}))
			defer source.Close()

			r, _, dir := testUsageRecorder(t)
			seedSnapshot(t, dir, "2026-12-09", "aaaaaaaaaaaaaaaa", testInstallID, map[string]usageCount{"search_flights": {Calls: 1}})
			if err := r.Send(context.Background(), source.URL, source.Client()); err == nil {
				t.Fatal("a redirect must be a failure, not an acknowledgement")
			}
			if n := landed.Load(); n != 0 {
				t.Fatalf("the redirect target received %d requests, want none", n)
			}
			if claims := claimNames(t, dir); len(claims) != 1 {
				t.Fatalf("claims = %v, want the report kept for a retry", claims)
			}
		})
	}
}

func TestUsageSendKeepsTheClaimWhenARejectionBodyIsCutShort(t *testing.T) {
	cut := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		// Promise a longer body than is sent: the connection ends early and the
		// client's read fails after the exact rejection code.
		w.Header().Set("Content-Length", "100")
		w.WriteHeader(http.StatusUnprocessableEntity)
		_, _ = w.Write([]byte(usageInvalidBody))
		w.(http.Flusher).Flush()
	}))
	defer cut.Close()

	r, _, dir := testUsageRecorder(t)
	seedSnapshot(t, dir, "2026-12-09", "aaaaaaaaaaaaaaaa", testInstallID, map[string]usageCount{"search_flights": {Calls: 1}})
	if err := r.Send(context.Background(), cut.URL, cut.Client()); err == nil {
		t.Fatal("a body that fails to read completely must be a failure")
	}
	if claims := claimNames(t, dir); len(claims) != 1 {
		t.Fatalf("claims = %v: a truncated rejection must not drop the file", claims)
	}
}
