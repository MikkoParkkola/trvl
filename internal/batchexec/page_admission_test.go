package batchexec

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

// A page the caller already holds is not sent; a served results page is handed
// over once; an answer that is no results page is never handed over.
func TestPageAdmission(t *testing.T) {
	for _, tc := range []struct {
		name       string
		held       bool
		body       string
		sent, kept int32
	}{
		{name: "held", held: true, body: pageWithRows},
		{name: "served", body: pageWithRows, sent: 1, kept: 1},
		{name: "no results page", body: "<html>something else</html>", sent: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var sent, kept atomic.Int32
			ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				sent.Add(1)
				_, _ = w.Write([]byte(tc.body))
			}))
			defer ts.Close()
			ctx := WithPageAdmission(context.Background(), PageAdmission{
				Held: func() bool { return tc.held },
				Kept: func(FlightsPage) { kept.Add(1) },
			})
			_, err := NewTestClientIn(ts.URL, t.TempDir()).FetchFlightsPage(ctx, FlightsPageURL+"?tfs=x")
			if errors.Is(err, ErrPageHeld) != tc.held {
				t.Errorf("err = %v, want ErrPageHeld: %v", err, tc.held)
			}
			if sent.Load() != tc.sent || kept.Load() != tc.kept {
				t.Errorf("sent %d and kept %d pages, want %d and %d", sent.Load(), kept.Load(), tc.sent, tc.kept)
			}
		})
	}
}
