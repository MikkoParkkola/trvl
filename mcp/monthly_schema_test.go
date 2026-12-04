package mcp

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/MikkoParkkola/trvl/internal/hotels"
	"github.com/MikkoParkkola/trvl/internal/models"
)

// A month-long stay: the core search (stubbed as it behaves for StayAuto)
// returns the rental annotated; both list tools show it with its monthly
// fields and the explaining note, and the cheapest-per-night line names the
// hotel, never the rent (#802).
func TestHotelListsShowMonthlyRentalForMonthLongStay(t *testing.T) {
	stubNightlyAndMonthly(t)
	searchHotelsFunc = func(_ context.Context, _ string, opts hotels.HotelSearchOptions) (*models.HotelSearchResult, error) {
		if opts.StayTerm != hotels.StayAuto {
			t.Errorf("stay term %v, want StayAuto", opts.StayTerm)
		}
		return &models.HotelSearchResult{Success: true, Count: 2, Hotels: []models.HotelResult{
			{Name: "Hotel Nightly", HotelID: "/g/nightly", Price: 2000, ComparablePrice: 2000, Currency: "EUR", PriceBasis: models.PriceBasisLeadIn,
				Sources: []models.PriceSource{{Provider: "booking", Price: 2000, Currency: "EUR", PriceBasis: models.PriceBasisLeadIn}}},
			{Name: "Wunderflats Flat", HotelID: "wf-1", Price: 1200, ComparablePrice: 1200, Currency: "EUR", PriceBasis: models.PriceBasisMonthly,
				HeadlineProvider: "wunderflats", MonthlyBilling: models.MonthlyBillingProratedDaily, NightlyEquivalent: 39.45,
				Sources: []models.PriceSource{{Provider: "wunderflats", Price: 1200, Currency: "EUR", PriceBasis: models.PriceBasisMonthly}}},
		}}, nil
	}
	long := map[string]any{"location": "Vienna", "check_in": "2027-04-10", "check_out": "2027-05-10"}
	for _, tool := range []string{"search_hotels", "search_hotels_with_details"} {
		reply := callGroundTool(t, tool, long)
		if reply.isError {
			t.Fatalf("%s: isError: %s", tool, reply.errText)
		}
		b, _ := json.Marshal(reply.structured)
		for _, want := range []string{`"Wunderflats Flat"`, `"price_basis":"monthly"`, `"nightly_equivalent":39.45`, `"monthly_billing":"prorated_daily"`} {
			if !strings.Contains(string(b), want) {
				t.Errorf("%s reply lacks %s", tool, want)
			}
		}
		if !strings.Contains(reply.userText, "Monthly rentals show their monthly rent") {
			t.Errorf("%s summary lacks the monthly note: %s", tool, reply.userText)
		}
		if strings.Contains(reply.userText, "1200/night") || strings.Contains(reply.userText, "Wunderflats Flat).") {
			t.Errorf("%s summary names the rent as a night's price: %s", tool, reply.userText)
		}
	}
}

// A monthly rent never becomes a room's stay total in the details fallback.
func TestPropertyLevelRoomsSkipMonthlyRent(t *testing.T) {
	h := models.HotelResult{Name: "Flat", Price: 1200, Currency: "EUR", PriceBasis: models.PriceBasisMonthly,
		Sources: []models.PriceSource{{Provider: "wunderflats", Price: 1200, Currency: "EUR", PriceBasis: models.PriceBasisMonthly}}}
	if rooms := propertyLevelRoomsFromHotelSources(h, models.AccommodationNeed{}, time.Now()); len(rooms) != 0 {
		t.Fatalf("monthly rent became %d room totals", len(rooms))
	}
}

// Both hotel list schemas describe the monthly-rental row fields (#802).
func TestHotelSchemasDescribeMonthlyRowFields(t *testing.T) {
	for name, schema := range map[string]interface{}{
		"search_hotels":              hotelSearchOutputSchema(),
		"search_hotels_with_details": hotelDetailsSearchOutputSchema(),
	} {
		b, err := json.Marshal(schema)
		if err != nil {
			t.Fatal(err)
		}
		for _, field := range []string{"nightly_equivalent", "monthly_billing", "min_stay_nights", "min_stay_months", "or monthly"} {
			if !strings.Contains(string(b), field) {
				t.Errorf("%s schema lacks %q", name, field)
			}
		}
	}
}
