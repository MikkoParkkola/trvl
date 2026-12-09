package livecheck

import (
	"errors"
	"strings"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/models"
)

func status(name, st, errMsg string) models.ProviderStatus {
	return models.ProviderStatus{ID: strings.ToLower(name), Name: name, Status: st, Error: errMsg}
}

func TestFlightFailure_AnsweredEmptyIsNotAnOutage(t *testing.T) {
	res := &models.FlightSearchResult{Success: true, ProviderStatuses: []models.ProviderStatus{status("Google", "ok", "")}}
	if err := flightFailure(res, nil); err != nil {
		t.Fatalf("providers answered with no flights: want nil, got %v", err)
	}
}

func TestFlightFailure_OutageNamesProviders(t *testing.T) {
	res := &models.FlightSearchResult{ProviderStatuses: []models.ProviderStatus{
		status("Google", "error", "google_refused cooldown_s=900"),
		status("Skiplagged", "error", "skiplagged init: HTTP 403"),
	}}
	err := flightFailure(res, nil)
	if err == nil {
		t.Fatal("every provider failed: want an error, got nil")
	}
	for _, want := range []string{"Google", "Skiplagged", "cooldown", "403"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q does not name %q", err, want)
		}
	}
	if !errors.Is(err, models.ErrRateLimited) {
		t.Errorf("throttle and edge block only: want ErrRateLimited so the probe skips, got %v", err)
	}
}

func TestFlightFailure_RealFailureIsNotTransient(t *testing.T) {
	res := &models.FlightSearchResult{ProviderStatuses: []models.ProviderStatus{
		status("Google", "error", "429 too many requests"),
		status("Kiwi", "error", "unexpected flight data format"),
		status("Skiplagged", "skipped", "disabled by user"),
	}}
	err := flightFailure(res, nil)
	if err == nil || errors.Is(err, models.ErrRateLimited) {
		t.Fatalf("a non-throttle failure must stay a failure, got %v", err)
	}
}

func TestFlightFailure_SearchErrorKeepsCauseAndNamesProviders(t *testing.T) {
	cause := errors.New("search exploded")
	res := &models.FlightSearchResult{ProviderStatuses: []models.ProviderStatus{status("Google", "error", "HTTP 500")}}
	err := flightFailure(res, cause)
	if !errors.Is(err, cause) || !strings.Contains(err.Error(), "Google") {
		t.Fatalf("want cause wrapped and provider named, got %v", err)
	}
	if got := flightFailure(nil, cause); got != cause {
		t.Fatalf("nil result: want the bare cause, got %v", got)
	}
}
