package batchexec

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

// Hand-made pages for each answer shape (MIK-11488). Pages captured from the
// feasibility run are added beside these once a real fetch is allowed.
const (
	pageWithRows = `<html><script>AF_initDataCallback({key: 'ds:0', hash: '1', data:[1], sideChannel: {}});</script>` +
		`<script>AF_initDataCallback({key: 'ds:1', hash: '2', data:[null,null,[[["row-a"],["row-b"]]],[[["row-c"]]],"a });" ], sideChannel: {}});</script></html>`
	pageEmptyResults = `<script>AF_initDataCallback({key: 'ds:1', hash: '2', data:[null,null,null,null], sideChannel: {}});</script>`
	pageErrorResp    = `<script>AF_initDataCallback({key: 'ds:1', hash: '2', data:[13,[["type.googleapis.com/travel.frontend.flights.ErrorResponse",[1]]]], sideChannel: {}});</script>`
	pageConsentForm  = `<html><form action="https://consent.google.com/save" method="POST"><input id="SOCS"></form></html>`
	pageOtherBlocks  = `<script>AF_initDataCallback({key: 'ds:0', hash: '1', data:[1], sideChannel: {}});</script>`
)

func TestClassifyFlightsPage(t *testing.T) {
	cases := []struct {
		name     string
		status   int
		location string
		body     string
		want     FlightsPageShape
	}{
		{"rows", http.StatusOK, "", pageWithRows, PageResults},
		{"valid empty search", http.StatusOK, "", pageEmptyResults, PageResults},
		{"error response in ds:1", http.StatusOK, "", pageErrorResp, PageErrorResponse},
		{"consent served in place", http.StatusOK, "", pageConsentForm, PageConsent},
		{"page without ds:1", http.StatusOK, "", pageOtherBlocks, PageNoData},
		{"empty body", http.StatusOK, "", "", PageNoData},
		{"bot check redirect", http.StatusFound, "https://www.google.com/sgsync?continue=x", "", PageBotCheck},
		{"consent redirect", http.StatusFound, "https://consent.google.com/ml?continue=x", "", PageConsent},
		{"unsupported redirect", http.StatusFound, "https://www.google.com/travel/flights/unsupported", "", PageUnsupported},
		{"other redirect", http.StatusFound, "https://www.google.com/somewhere", "", PageHTTPStatus},
		{"server error", http.StatusInternalServerError, "", "", PageHTTPStatus},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := classifyFlightsPage(tc.status, tc.location, []byte(tc.body))
			if got.Shape != tc.want {
				t.Fatalf("shape = %d, want %d", got.Shape, tc.want)
			}
			if (got.Shape == PageResults) != (got.Data != nil) {
				t.Fatalf("Data set = %v for shape %d; only a results page carries data", got.Data != nil, got.Shape)
			}
		})
	}
}

// The ds:1 rows land where ExtractFlightData reads the RPC's rows, so the
// existing row decoding applies unchanged. A "});" inside a string in the
// data must not cut the block short.
func TestResultsPageFeedsExtractFlightData(t *testing.T) {
	page := classifyFlightsPage(http.StatusOK, "", []byte(pageWithRows))
	rows, err := ExtractFlightData(page.Data)
	if err != nil {
		t.Fatalf("ExtractFlightData: %v", err)
	}
	if len(rows) != 3 {
		t.Fatalf("got %d rows, want 3 (two from [2], one from [3])", len(rows))
	}
}

// pageServer answers /travel/flights with the given status, Location and body,
// and every other path with 200 "ok". It counts page requests.
func pageServer(t *testing.T, status int, location, body string) (*httptest.Server, *atomic.Int32) {
	t.Helper()
	var pages atomic.Int32
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != flightsPagePath {
			_, _ = w.Write([]byte("ok"))
			return
		}
		pages.Add(1)
		if location != "" {
			w.Header().Set("Location", location)
		}
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(ts.Close)
	return ts, &pages
}

// A bot check, a consent page or an ErrorResponse stops the search, arms the
// Flights cooldown, and the next page fetch goes nowhere. Hotels keep going.
func TestFetchFlightsPageRefusalStopsWithoutRetry(t *testing.T) {
	for _, tc := range []struct {
		name, location, body string
		status               int
		allGoogle            bool // a rate limit pauses every Google call, not only Flights
	}{
		{"bot check", "/sgsync?continue=x", "", http.StatusFound, false},
		{"consent redirect", "https://consent.google.com/ml", "", http.StatusFound, false},
		{"error response", "", pageErrorResp, http.StatusOK, false},
		{"HTTP 403", "", "", http.StatusForbidden, false},
		{"HTTP 429", "", "", http.StatusTooManyRequests, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ts, pages := pageServer(t, tc.status, tc.location, tc.body)
			c := NewTestClient(ts.URL)
			c.refusalDir = t.TempDir()
			ctx := context.Background()
			if _, err := c.FetchFlightsPage(ctx, FlightsPageURL+"?tfs=x"); err == nil {
				t.Fatal("first fetch succeeded, want a refusal")
			}
			if _, err := c.FetchFlightsPage(ctx, FlightsPageURL+"?tfs=x"); !errors.Is(err, ErrRefused) {
				t.Fatalf("second fetch err = %v, want ErrRefused (cooldown)", err)
			}
			if got := pages.Load(); got != 1 {
				t.Fatalf("page requests = %d, want 1: a refusal is never retried", got)
			}
			err := hotelsCall(c)
			if tc.allGoogle && !errors.Is(err, ErrRefused) {
				t.Fatalf("Hotels call after a 429: %v, want ErrRefused (all-Google pause)", err)
			}
			if !tc.allGoogle && err != nil {
				t.Fatalf("Hotels call after a page refusal: %v, want it sent", err)
			}
		})
	}
}

// A redirect is reported, never followed: the bot check's own page is not
// fetched.
func TestFetchFlightsPageDoesNotFollowRedirect(t *testing.T) {
	ts, _ := pageServer(t, http.StatusFound, "/sgsync?continue=x", "")
	c := NewTestClient(ts.URL)
	c.refusalDir = t.TempDir()
	page, _ := c.FetchFlightsPage(context.Background(), FlightsPageURL+"?tfs=x")
	if page.Shape != PageBotCheck || page.Status != http.StatusFound {
		t.Fatalf("page = %+v, want the 302 itself classified as the bot check", page)
	}
}

// The page request carries exactly one cookie header: trvl's fixed consent
// answer, shared with Google Hotels. Nothing from a browser, nothing else.
func TestFetchFlightsPageSendsOnlyTheConsentCookie(t *testing.T) {
	var got []string
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.Header.Values("Cookie")
		_, _ = w.Write([]byte(pageWithRows))
	}))
	t.Cleanup(ts.Close)
	c := NewTestClient(ts.URL)
	c.refusalDir = t.TempDir()
	if _, err := c.FetchFlightsPage(context.Background(), FlightsPageURL+"?tfs=x"); err != nil {
		t.Fatalf("fetch: %v", err)
	}
	if len(got) != 1 || got[0] != GoogleConsentCookie {
		t.Fatalf("Cookie headers = %q, want exactly [%q]", got, GoogleConsentCookie)
	}
}

func TestFetchFlightsPageReturnsRows(t *testing.T) {
	ts, _ := pageServer(t, http.StatusOK, "", pageWithRows)
	c := NewTestClient(ts.URL)
	c.refusalDir = t.TempDir()
	page, err := c.FetchFlightsPage(context.Background(), FlightsPageURL+"?tfs=x")
	if err != nil || page.Shape != PageResults {
		t.Fatalf("page = %+v, err = %v; want results", page, err)
	}
}
