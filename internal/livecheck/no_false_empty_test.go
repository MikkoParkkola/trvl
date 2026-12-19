package livecheck

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/models"
)

// MIK-11488: when refused sources leave a route with no fare, the price check
// failed; it did not find "nothing". A watch must not store that as a result.

const googleBlocked13 = "google flights blocked the request (code 13); Google turns away automated flight searches"

// Nightly of 2026-12-19, issue 1017: Google refused, Skiplagged answered 403,
// Kiwi answered without a HEL-LHR fare. Base code turned this into price 0.
func TestCheckPrice_Night20261219_GoogleRefusedSkiplagged403KiwiEmpty(t *testing.T) {
	stubSearches(t, &models.FlightSearchResult{Success: true, ProviderStatuses: []models.ProviderStatus{
		status("Google", "error", googleBlocked13),
		status("Skiplagged", "error", "skiplagged init: HTTP 403"),
		status("Kiwi", "ok", ""),
	}}, nil, nil, nil)
	price, cur, _, err := Checker{}.CheckPrice(context.Background(), dated)
	if err == nil || price != 0 || cur != "" {
		t.Fatalf("want an error and no price, got price=%v cur=%q err=%v", price, cur, err)
	}
	if !transientOutage(err) {
		t.Errorf("every failure was a refusal, so the probe must skip it; got %v", err)
	}
	if strings.Contains(err.Error(), models.ErrRateLimited.Error()) {
		t.Errorf("error text repeats the shared rate-limit sentence: %q", err)
	}
}

func TestCheckPrice_IncompleteWithOnlyUnpricedFlightsIsAnOutage(t *testing.T) {
	stubSearches(t, &models.FlightSearchResult{Success: true, Flights: []models.FlightResult{{Price: 0}}, ProviderStatuses: []models.ProviderStatus{
		status("Google", "error", googleBlocked13),
		status("Kiwi", "ok", ""),
	}}, nil, nil, nil)
	if price, _, _, err := (Checker{}).CheckPrice(context.Background(), dated); err == nil || price != 0 {
		t.Fatalf("rows without a price plus a refused source: want an error, got price=%v err=%v", price, err)
	}
}

func TestCheckPrice_IncompleteEmptyWithRealFailureIsNotTransient(t *testing.T) {
	stubSearches(t, &models.FlightSearchResult{Success: true, ProviderStatuses: []models.ProviderStatus{
		status("Google", "error", "extract flights: unexpected flight data format"),
		status("Kiwi", "ok", ""),
	}}, nil, nil, nil)
	_, _, _, err := Checker{}.CheckPrice(context.Background(), dated)
	if err == nil || transientOutage(err) {
		t.Fatalf("format drift next to an empty answer must fail the probe, got %v", err)
	}
}

// A refusal beside a parser failure and an empty answer: the parser failure
// decides, so the probe must not skip.
func TestCheckPrice_IncompleteBlockedPlusParserFailureIsNotTransient(t *testing.T) {
	stubSearches(t, &models.FlightSearchResult{Success: true, ProviderStatuses: []models.ProviderStatus{
		status("Google", "error", googleBlocked13),
		status("Skiplagged", "error", "extract flights: unexpected flight data format"),
		status("Kiwi", "ok", ""),
	}}, nil, nil, nil)
	_, _, _, err := Checker{}.CheckPrice(context.Background(), dated)
	if err == nil || transientOutage(err) {
		t.Fatalf("a parser failure among the failures must fail the probe, got %v", err)
	}
}

// A provider error that already carries the shared sentinel sentence must not
// show it in the outage text, and the outage stays transient.
func TestCheckPrice_TransientOutageTextDropsNestedSentinel(t *testing.T) {
	cause := fmt.Errorf("google flights rate-limited (HTTP 429): %w", models.ErrRateLimited)
	stubSearches(t, &models.FlightSearchResult{ProviderStatuses: []models.ProviderStatus{
		status("Google", "error", cause.Error()),
	}}, cause, nil, nil)
	_, _, _, err := Checker{}.CheckPrice(context.Background(), dated)
	if err == nil || !transientOutage(err) {
		t.Fatalf("want a transient outage, got %v", err)
	}
	if strings.Contains(err.Error(), models.ErrRateLimited.Error()) {
		t.Errorf("outage text repeats the shared rate-limit sentence: %q", err)
	}
}

// No statuses and no flights is what a stubbed checker returns: it must stay
// 0 with no error so the live probe still catches a stub.
func TestCheckPrice_NoStatusesNoFlightsStaysZeroNil(t *testing.T) {
	stubSearches(t, &models.FlightSearchResult{Success: true}, nil, nil, nil)
	if price, _, _, err := (Checker{}).CheckPrice(context.Background(), dated); err != nil || price != 0 {
		t.Fatalf("want 0 and no error, got price=%v err=%v", price, err)
	}
}

// Row 1.6 (control): a date-range search reported as failed because every day
// was refused reaches the watch as a transient failed check, not price 0.
func TestCheckPrice_RefusedDateRangeIsATransientFailedCheck(t *testing.T) {
	w := dated
	w.DepartDate, w.DepartFrom, w.DepartTo = "", "2027-01-10", "2027-01-20"
	stubSearches(t, nil, nil, &models.DateSearchResult{Error: "no date priced: 2027-01-10: " + googleBlocked13}, nil)
	price, _, _, err := Checker{}.CheckPrice(context.Background(), w)
	if err == nil || price != 0 || !transientOutage(err) {
		t.Fatalf("want a transient failed check, got price=%v err=%v", price, err)
	}
}
