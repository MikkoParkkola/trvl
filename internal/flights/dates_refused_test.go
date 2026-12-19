package flights

import (
	"context"
	"errors"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/batchexec"
	"github.com/MikkoParkkola/trvl/internal/models"
)

// MIK-11488 row 1.6: a date-range search where no day was priced and at least
// one day's search did not finish is a failed search, not an empty one.

const blockedText = "google flights blocked the request (code 13); Google turns away automated flight searches"

// stubDays answers each day's search from byDate (default: complete and empty).
func stubDays(t *testing.T, byDate map[string]*models.FlightSearchResult) {
	t.Helper()
	prev := searchDateFlights
	t.Cleanup(func() { searchDateFlights = prev })
	searchDateFlights = func(_ context.Context, _ *batchexec.Client, _, _, date string, _ SearchOptions) (*models.FlightSearchResult, error) {
		if r, ok := byDate[date]; ok {
			return r, nil
		}
		return &models.FlightSearchResult{Success: true, ProviderStatuses: []models.ProviderStatus{{ID: "google", Status: models.StatusOK}}}, nil
	}
}

func refusedDay() *models.FlightSearchResult {
	return &models.FlightSearchResult{Success: true, ProviderStatuses: []models.ProviderStatus{
		{ID: "google", Name: "Google Flights", Status: models.StatusError, Error: blockedText},
		{ID: "kiwi", Name: "Kiwi", Status: models.StatusOK},
	}}
}

var rangeOpts = DateSearchOptions{FromDate: "2027-03-01", ToDate: "2027-03-02"}

func TestSearchDates_EveryDayRefusedIsAFailedSearch(t *testing.T) {
	stubDays(t, map[string]*models.FlightSearchResult{"2027-03-01": refusedDay(), "2027-03-02": refusedDay()})
	res, err := SearchDates(context.Background(), "HEL", "LHR", rangeOpts)
	if err != nil {
		t.Fatalf("err = %v", err)
	}
	if res.Success || res.Error == "" {
		t.Fatalf("every day refused: want Success=false with an Error, got %+v", res)
	}
	if got := models.ClassifyProviderReason(res.Error); got != models.ReasonBlocked {
		t.Fatalf("Error %q reads %q, want blocked", res.Error, got)
	}
}

// The day whose failure is not a refusal decides, whatever the date order.
func TestSearchDates_HardFailureWinsOverRefusal(t *testing.T) {
	hard := &models.FlightSearchResult{Success: true, ProviderStatuses: []models.ProviderStatus{
		{ID: "google", Name: "Google Flights", Status: models.StatusError, Error: "extract flights: unexpected flight data format"},
		{ID: "kiwi", Name: "Kiwi", Status: models.StatusOK},
	}}
	stubDays(t, map[string]*models.FlightSearchResult{"2027-03-01": refusedDay(), "2027-03-02": hard})
	res, _ := SearchDates(context.Background(), "HEL", "LHR", rangeOpts)
	if res.Success || models.ClassifyProviderReason(res.Error) != models.ReasonOther {
		t.Fatalf("want a failed search read as other, got Success=%v Error=%q", res.Success, res.Error)
	}
}

func TestSearchDates_CompleteEmptyAndPricedStayAsToday(t *testing.T) {
	stubDays(t, nil)
	if res, _ := SearchDates(context.Background(), "HEL", "LHR", rangeOpts); !res.Success || len(res.Dates) != 0 {
		t.Fatalf("every day answered empty: want Success and no dates, got %+v", res)
	}
	priced := &models.FlightSearchResult{Success: true, Flights: []models.FlightResult{{Price: 90, Currency: "EUR"}}}
	stubDays(t, map[string]*models.FlightSearchResult{"2027-03-01": priced, "2027-03-02": refusedDay()})
	if res, _ := SearchDates(context.Background(), "HEL", "LHR", rangeOpts); !res.Success || len(res.Dates) != 1 {
		t.Fatalf("one day priced: want Success and that date, got %+v", res)
	}
}

// A scan cancelled before its days start did not finish: not an empty range.
func TestSearchDates_CancelledScanIsNotEmpty(t *testing.T) {
	stubDays(t, nil)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if res, _ := SearchDates(ctx, "HEL", "LHR", rangeOpts); res.Success {
		t.Fatalf("cancelled scan: want a failed search, got %+v", res)
	}
}

// A day that returns both a result and an error is judged on both: a hard
// provider failure inside the result wins over a refusal in the error.
func TestSearchDates_ResultAndErrorBothCount(t *testing.T) {
	prev := searchDateFlights
	t.Cleanup(func() { searchDateFlights = prev })
	searchDateFlights = func(context.Context, *batchexec.Client, string, string, string, SearchOptions) (*models.FlightSearchResult, error) {
		return &models.FlightSearchResult{ProviderStatuses: []models.ProviderStatus{
			{ID: "kiwi", Name: "Kiwi", Status: models.StatusError, Error: "extract flights: unexpected flight data format"},
		}}, errors.New(blockedText)
	}
	res, _ := SearchDates(context.Background(), "HEL", "LHR", rangeOpts)
	if res.Success || models.ClassifyProviderReason(res.Error) != models.ReasonOther {
		t.Fatalf("want a failed search read as other, got Success=%v Error=%q", res.Success, res.Error)
	}
}
