package mcp

import (
	"context"
	"strings"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/flights"
)

// MIK-11192: the MCP tools take the same provider list and per-provider
// timeout as the CLI.
func TestProviderListArgsAdvertised(t *testing.T) {
	flightProps := searchFlightsTool().InputSchema.Properties
	hotelProps := searchHotelsTool().InputSchema.Properties
	for _, arg := range []string{"provider", "provider_timeout"} {
		if _, ok := flightProps[arg]; !ok {
			t.Errorf("search_flights schema is missing %q", arg)
		}
		if _, ok := hotelProps[arg]; !ok {
			t.Errorf("search_hotels schema is missing %q", arg)
		}
	}
}

func TestDispatchFlightSearch_ProviderList(t *testing.T) {
	_, err := dispatchFlightSearch(context.Background(), map[string]any{"provider": "skiplagged,google"},
		"HEL", "BCN", "2027-03-01", flights.SearchOptions{})
	if err == nil || !strings.Contains(err.Error(), "google and kiwi run together as the default search") {
		t.Fatalf("err = %v, want the google/kiwi-in-a-list refusal", err)
	}
	_, err = dispatchFlightSearch(context.Background(), map[string]any{"provider": "skiplagged,ryanair"},
		"HEL,TLL", "BCN", "2027-03-01", flights.SearchOptions{})
	if err == nil || !strings.Contains(err.Error(), "exactly one origin and one destination") {
		t.Fatalf("err = %v, want the multi-airport refusal for a provider list", err)
	}
}
