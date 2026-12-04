package ground

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/MikkoParkkola/trvl/internal/breaker"
	"github.com/MikkoParkkola/trvl/internal/models"
)

// SNCF Connect answers trvl's calendar and legacy BFF paths with 404 and its
// one live search endpoint with a DataDome block (#884). Ground search must
// say so in a status row without sending a request or starting a browser.

func TestSNCFExplicitSearchReportsBlockedWithoutRequest(t *testing.T) {
	date := time.Now().AddDate(0, 0, 14).Format("2006-01-02")
	opts := SearchOptions{Currency: "EUR", Providers: []string{"sncf"}, NoCache: true, NoHacks: true}

	// More searches than the breaker threshold: a launched-and-failing SNCF
	// would trip it, a never-launched one cannot.
	var res *models.GroundSearchResult
	for i := 0; i <= breaker.DefaultThreshold; i++ {
		var err error
		res, err = SearchByName(context.Background(), "Paris", "Lyon", date, opts)
		if err != nil {
			t.Fatalf("search: %v", err)
		}
	}

	if len(res.Routes) != 0 {
		t.Fatalf("got %d SNCF routes, want none", len(res.Routes))
	}
	var row *models.ProviderStatus
	for i := range res.ProviderStatuses {
		if res.ProviderStatuses[i].ID == "sncf" {
			row = &res.ProviderStatuses[i]
		}
	}
	if row == nil {
		t.Fatalf("no sncf status row in %+v", res.ProviderStatuses)
	}
	if row.Status != models.StatusDisabled || row.Reason != models.ReasonBlocked {
		t.Fatalf("sncf row = %s/%s, want %s/%s", row.Status, row.Reason, models.StatusDisabled, models.ReasonBlocked)
	}
	if !strings.Contains(row.FixHint, "DataDome") || !strings.Contains(row.FixHint, "Trainline") {
		t.Fatalf("fix hint %q should name DataDome and the providers that still cover French trains", row.FixHint)
	}
	if row.Error != "" {
		t.Fatalf("sncf row carries an error %q; a disabled provider was not attempted", row.Error)
	}
	if groundBreaker.Tripped("sncf") {
		t.Fatal("sncf tripped the circuit breaker, so it was launched")
	}
}

func TestSNCFNotServedRouteStaysSkipped(t *testing.T) {
	date := time.Now().AddDate(0, 0, 14).Format("2006-01-02")
	opts := SearchOptions{Currency: "EUR", Providers: []string{"sncf"}, NoCache: true, NoHacks: true}
	res, err := SearchByName(context.Background(), "Prague", "Vienna", date, opts)
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	for _, st := range res.ProviderStatuses {
		if st.ID == "sncf" && (st.Status != models.StatusSkipped || st.Reason != models.ReasonRouteNotServed) {
			t.Fatalf("sncf on a non-French pair = %s/%s, want skipped/route_not_served", st.Status, st.Reason)
		}
	}
}

func TestBrowserScrapeRoutesNoLongerServesSNCF(t *testing.T) {
	_, err := BrowserScrapeRoutes(context.Background(), "sncf", "Paris", "Lyon", "2026-12-20", "EUR")
	if !errors.Is(err, errBrowserScraperUnsupportedProvider) {
		t.Fatalf("BrowserScrapeRoutes(sncf) = %v, want errBrowserScraperUnsupportedProvider", err)
	}
}
