package flights

import (
	"testing"

	"github.com/MikkoParkkola/trvl/internal/models"
)

// MIK-11197: the shared policy step every surface runs also labels each link.
func TestApplySharedFlightPolicy_LabelsBookingLinks(t *testing.T) {
	res := &models.FlightSearchResult{Success: true, Flights: []models.FlightResult{
		{Provider: "ryanair", Price: 30, Currency: "EUR", BookingURL: "https://www.ryanair.com/gb/en/trip/flights/select?dateOut=2027-03-01"},
		{Provider: "skiplagged", Price: 40, Currency: "EUR", BookingURL: "https://skiplagged.com/x"},
		{Provider: "kiwi", Price: 50, Currency: "EUR"},
	}}
	ApplySharedFlightPolicy(res, nil, false)
	want := []models.BookingURLKind{models.BookingURLSearch, models.BookingURLUnknown, ""}
	for i, f := range res.Flights {
		if f.BookingURLKind != want[i] {
			t.Errorf("flight %d (%s) kind = %q, want %q", i, f.Provider, f.BookingURLKind, want[i])
		}
	}
}
