package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/batchexec"
	"github.com/MikkoParkkola/trvl/internal/flights"
	"github.com/MikkoParkkola/trvl/internal/models"
)

// MIK-8041: --provider and cabin comparison must not hide why providers failed.

func TestSoloProviderFailureBecomesAStatus(t *testing.T) {
	base := errors.New("ryanair: HTTP 403 Forbidden")
	var out bytes.Buffer
	err := reportFlightFailure(&out, "json", soloFailureResult(nil, "ryanair", base), base)
	if !errors.Is(err, base) {
		t.Fatalf("the failure must still be returned, got %v", err)
	}
	var got models.FlightSearchResult
	if jsonErr := json.Unmarshal(out.Bytes(), &got); jsonErr != nil {
		t.Fatalf("stdout must be JSON: %v\n%s", jsonErr, out.String())
	}
	if len(got.ProviderStatuses) != 1 || got.ProviderStatuses[0].ID != "ryanair" || got.ProviderStatuses[0].Reason != models.ReasonBlocked {
		t.Fatalf("JSON must carry the provider and its reason, got %+v", got.ProviderStatuses)
	}
	keep := &models.FlightSearchResult{ProviderStatuses: []models.ProviderStatus{{ID: "x", Error: "y"}}}
	if soloFailureResult(keep, "ryanair", base) != keep {
		t.Fatal("an existing result must be kept as it is")
	}
}

func TestCabinComparisonFailsWhenEveryCabinFails(t *testing.T) {
	opts := flights.SearchOptions{SearchOverride: func(_ context.Context, _, _, _ string, _ flights.SearchOptions) (*models.FlightSearchResult, error) {
		err := errors.New("all flight providers failed")
		return &models.FlightSearchResult{Error: err.Error(), ProviderStatuses: []models.ProviderStatus{
			{ID: "google_flights", Name: "Google Flights", Status: models.StatusRateLimited, Error: "HTTP 403 Forbidden"},
		}}, err
	}}
	var err error
	out := captureStdout(t, func() {
		err = runCabinComparison(context.Background(), []string{"HEL"}, []string{"CDG"}, "2026-11-01", opts, "json")
	})
	if err == nil {
		t.Fatal("every cabin search failed; the command must exit non-zero")
	}
	var cabins []cabinResult
	if jsonErr := json.Unmarshal([]byte(out), &cabins); jsonErr != nil {
		t.Fatalf("stdout must be the cabin JSON: %v\n%s", jsonErr, out)
	}
	if len(cabins) == 0 || len(cabins[0].ProviderStatuses) == 0 || cabins[0].ProviderStatuses[0].Reason != models.ReasonBlocked {
		t.Fatalf("cabin JSON must carry provider statuses with reasons, got %+v", cabins)
	}
	if !strings.Contains(err.Error(), "Google Flights: blocked") {
		t.Fatalf("the error must name the failed provider and reason, got %q", err)
	}
}

func TestCabinComparisonSucceedsWhenACabinAnswers(t *testing.T) {
	opts := flights.SearchOptions{SearchOverride: func(_ context.Context, _, _, _ string, o flights.SearchOptions) (*models.FlightSearchResult, error) {
		if o.CabinClass == models.Economy {
			return &models.FlightSearchResult{Success: true, Count: 1, Flights: []models.FlightResult{{Price: 99, Currency: "EUR"}}}, nil
		}
		err := errors.New("all flight providers failed")
		return &models.FlightSearchResult{Error: err.Error()}, err
	}}
	var err error
	out := captureStdout(t, func() {
		err = runCabinComparison(context.Background(), []string{"HEL"}, []string{"CDG"}, "2026-11-01", opts, "json")
	})
	if err != nil {
		t.Fatalf("one cabin answered; the comparison succeeds, got %v", err)
	}
	var cabins []cabinResult
	if jsonErr := json.Unmarshal([]byte(out), &cabins); jsonErr != nil {
		t.Fatalf("stdout must be the cabin JSON: %v", jsonErr)
	}
	for _, c := range cabins {
		if c.Price == 0 && len(c.ProviderStatuses) == 0 && c.Error == "" {
			t.Fatalf("a failed cabin must say why, got %+v", c)
		}
	}
}

// With several origins, each cabin runs a multi-airport search. When every
// pair of every cabin fails, the comparison must still fail and carry each
// route's provider and reason (MIK-8041, depends on SearchMultiAirport).
func TestCabinComparisonMultiAirportFailsWhenEveryPairFails(t *testing.T) {
	opts := flights.SearchOptions{SearchOverride: func(_ context.Context, _, _, _ string, _ flights.SearchOptions) (*models.FlightSearchResult, error) {
		err := errors.New("google flights blocked the request (HTTP 403)")
		return &models.FlightSearchResult{Error: err.Error(), ProviderStatuses: []models.ProviderStatus{
			{ID: "google_flights", Name: "Google Flights", Status: models.StatusRateLimited, Error: "HTTP 403 Forbidden"},
		}}, err
	}}
	var err error
	out := captureStdout(t, func() {
		err = runCabinComparison(context.Background(), []string{"HEL", "TKU"}, []string{"CDG"}, "2026-11-01", opts, "json")
	})
	if err == nil {
		t.Fatal("every pair of every cabin failed; the command must exit non-zero")
	}
	var cabins []cabinResult
	if jsonErr := json.Unmarshal([]byte(out), &cabins); jsonErr != nil {
		t.Fatalf("stdout must be the cabin JSON: %v\n%s", jsonErr, out)
	}
	if len(cabins) == 0 {
		t.Fatal("cabin JSON must list the cabins")
	}
	var names []string
	for _, st := range cabins[0].ProviderStatuses {
		names = append(names, st.Name+"="+st.Reason)
	}
	got := strings.Join(names, ",")
	for _, want := range []string{"Google Flights (HEL-CDG)=blocked", "Google Flights (TKU-CDG)=blocked"} {
		if !strings.Contains(got, want) {
			t.Fatalf("cabin statuses must include %q, got %q", want, got)
		}
	}
	if !strings.Contains(err.Error(), "HEL-CDG") || !strings.Contains(err.Error(), "TKU-CDG") {
		t.Fatalf("the error must name both failed routes, got %q", err)
	}
}

// MIK-11488 RT.7: a `trvl flights` run is one user action, so the user's own
// route may ask Google its one page. The override tries that page against a
// closed local port: a refused connection proves the request was let out,
// while a search without the allowance answers "not asked" without dialling.
func TestFlightsCommandLetsTheUserRouteAskGoogle(t *testing.T) {
	closed := batchexec.NewTestClient("http://127.0.0.1:1")
	var route, answer string
	probe := func(ctx context.Context, from, to, day string, o flights.SearchOptions) (*models.FlightSearchResult, error) {
		route = from + "-" + to
		o.SearchOverride = nil
		_, err := flights.SearchGooglePage(ctx, closed, from, to, day, o)
		if err != nil {
			answer = err.Error()
		}
		return &models.FlightSearchResult{}, nil
	}
	_, _ = searchFlightsCommand(t.Context(), nil, []string{"HEL"}, []string{"NRT"}, "2026-06-15", flights.SearchOptions{SearchOverride: probe})
	if route != "HEL-NRT" || answer == "" || strings.HasPrefix(answer, "not asked") {
		t.Fatalf("route %q, page answer %q; want HEL-NRT let out to Google", route, answer)
	}
}
