package livecheck

import (
	"context"
	"errors"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/batchexec"
	"github.com/MikkoParkkola/trvl/internal/flights"
	"github.com/MikkoParkkola/trvl/internal/models"
	"github.com/MikkoParkkola/trvl/internal/watch"
)

// transientOutage is the live probe's skip rule: only a typed throttle, edge
// block or timeout outage (or a client refusal during cooldown) is noise. Text
// that merely contains a marker word such as "429" is not.
func transientOutage(err error) bool {
	return errors.Is(err, models.ErrRateLimited) || errors.Is(err, batchexec.ErrRefused)
}

func stubSearches(t *testing.T, fl *models.FlightSearchResult, flErr error, cal *models.DateSearchResult, calErr error) {
	t.Helper()
	prevF, prevC := searchFlights, searchCalendar
	t.Cleanup(func() { searchFlights, searchCalendar = prevF, prevC })
	searchFlights = func(context.Context, string, string, string, flights.SearchOptions) (*models.FlightSearchResult, error) {
		return fl, flErr
	}
	searchCalendar = func(context.Context, string, string, flights.CalendarOptions) (*models.DateSearchResult, error) {
		return cal, calErr
	}
}

var dated = watch.Watch{Type: "flight", Origin: "HEL", Destination: "LHR", DepartDate: "2027-01-20", Currency: "EUR"}

func TestCheckPrice_FlightOutageIsAnErrorNotAPrice(t *testing.T) {
	stubSearches(t, &models.FlightSearchResult{ProviderStatuses: []models.ProviderStatus{
		status("Google", "error", "google_refused cooldown_s=900"),
		status("Skiplagged", "error", "skiplagged init: HTTP 403"),
	}}, nil, nil, nil)
	price, _, _, err := Checker{}.CheckPrice(context.Background(), dated)
	if err == nil || price != 0 {
		t.Fatalf("outage: want an error and no price, got price=%v err=%v", price, err)
	}
	if !transientOutage(err) {
		t.Errorf("throttle and block outage must be transient for the probe, got %v", err)
	}
}

func TestCheckPrice_FlightAnsweredEmptyIsNoPriceNoError(t *testing.T) {
	stubSearches(t, &models.FlightSearchResult{Success: true, ProviderStatuses: []models.ProviderStatus{status("Google", "ok", "")}}, nil, nil, nil)
	price, cur, date, err := Checker{}.CheckPrice(context.Background(), dated)
	if err != nil || price != 0 || cur != "" || date != "" {
		t.Fatalf("answered with no flights: want 0 and no error, got %v %q %q %v", price, cur, date, err)
	}
}

func TestCheckPrice_FlightQuote(t *testing.T) {
	stubSearches(t, &models.FlightSearchResult{Success: true, Flights: []models.FlightResult{{Price: 120, Currency: "EUR"}}}, nil, nil, nil)
	price, cur, date, err := Checker{}.CheckPrice(context.Background(), dated)
	if err != nil || price != 120 || cur != "EUR" || date != dated.DepartDate {
		t.Fatalf("want 120 EUR on the watched date, got %v %q %q %v", price, cur, date, err)
	}
}

func TestCheckPrice_CalendarOutageAndEmpty(t *testing.T) {
	w := watch.Watch{Type: "flight", Origin: "HEL", Destination: "LHR", DepartFrom: "2027-01-10", DepartTo: "2027-01-20", Currency: "EUR"}

	stubSearches(t, nil, nil, &models.DateSearchResult{Error: "HTTP 429 too many requests"}, nil)
	if _, _, _, err := (Checker{}).CheckPrice(context.Background(), w); !transientOutage(err) {
		t.Errorf("throttled calendar search: want a transient error, got %v", err)
	}

	stubSearches(t, nil, nil, &models.DateSearchResult{Success: true}, nil)
	if price, _, _, err := (Checker{}).CheckPrice(context.Background(), w); err != nil || price != 0 {
		t.Errorf("calendar answered with no dates: want 0 and no error, got %v %v", price, err)
	}
}

func TestTransientOutage_IsTypedNotTextual(t *testing.T) {
	for _, tc := range []struct {
		name string
		err  error
		want bool
	}{
		{"typed throttle", models.ErrRateLimited, true},
		{"client refusal in cooldown", batchexec.ErrRefused, true},
		{"marker word in a real failure", errors.New("parse failed: unexpected 429 bytes in body"), false},
		{"nil", nil, false},
	} {
		if got := transientOutage(tc.err); got != tc.want {
			t.Errorf("%s: transientOutage = %v, want %v", tc.name, got, tc.want)
		}
	}
}
