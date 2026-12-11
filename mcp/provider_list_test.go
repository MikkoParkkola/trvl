package mcp

import (
	"context"
	"strings"
	"testing"
	"time"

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

func TestArgProviderTimeout(t *testing.T) {
	tests := []struct {
		name    string
		args    map[string]any
		want    time.Duration
		wantErr bool
	}{
		{name: "absent means default", args: map[string]any{}, want: 0},
		{name: "empty means default", args: map[string]any{"provider_timeout": " "}, want: 0},
		{name: "duration string", args: map[string]any{"provider_timeout": "8s"}, want: 8 * time.Second},
		{name: "garbage is refused", args: map[string]any{"provider_timeout": "soon"}, wantErr: true},
		{name: "zero is the default, like the CLI", args: map[string]any{"provider_timeout": "0s"}, want: 0},
		{name: "negative is refused", args: map[string]any{"provider_timeout": "-3s"}, wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := argProviderTimeout(tt.args)
			if (err != nil) != tt.wantErr || got != tt.want {
				t.Fatalf("got %v, %v; want %v, wantErr=%v", got, err, tt.want, tt.wantErr)
			}
		})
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
