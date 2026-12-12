package mcp

import (
	"context"
	"strings"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/hotels"
	"github.com/MikkoParkkola/trvl/internal/models"
)

// MIK-11348: hotels dropped for a data-error price are counted in both hotel
// tools' summaries, in the structured reply, and in both output schemas.
func TestImplausibleOmittedReachesBothHotelTools(t *testing.T) {
	stubNightlyAndMonthly(t)
	searchHotelsFunc = func(context.Context, string, hotels.HotelSearchOptions) (*models.HotelSearchResult, error) {
		return &models.HotelSearchResult{Success: true, Count: 1, ImplausibleOmitted: 2, Hotels: []models.HotelResult{
			{Name: "Hotel Fine", HotelID: "/g/fine", Price: 90, Currency: "EUR", PropertyType: "hotel"},
		}}, nil
	}
	for _, tool := range []string{"search_hotels", "search_hotels_with_details"} {
		reply := callGroundTool(t, tool, stayArgs)
		if reply.isError {
			t.Fatalf("%s: isError: %s", tool, reply.errText)
		}
		if got, _ := reply.structured["implausible_omitted"].(float64); got != 2 {
			t.Errorf("%s implausible_omitted = %v, want 2", tool, reply.structured["implausible_omitted"])
		}
		if !strings.Contains(reply.userText, "Left out 2 hotels") {
			t.Errorf("%s summary lacks the count: %q", tool, reply.userText)
		}
	}
	for name, schema := range map[string]interface{}{
		"search_hotels":              hotelSearchOutputSchema(),
		"search_hotels_with_details": hotelDetailsSearchOutputSchema(),
	} {
		props := schema.(map[string]interface{})["properties"].(map[string]interface{})
		if _, ok := props["implausible_omitted"]; !ok {
			t.Errorf("%s schema lacks implausible_omitted", name)
		}
	}
}
