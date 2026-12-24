package mcp

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/MikkoParkkola/trvl/internal/batchexec"
	"github.com/MikkoParkkola/trvl/internal/flights"
	"github.com/MikkoParkkola/trvl/internal/models"
	"github.com/MikkoParkkola/trvl/internal/searchctx"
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

// MIK-11488 RT.7: one search_flights call is one user action, so the user's
// own route may ask Google its one page. The probe tries that page against a
// closed local port: a refused connection shows the request was let out; with
// no allowance the page answers "not asked" and never dials.
func TestFlightToolLetsTheUserRouteAskGoogle(t *testing.T) {
	closed := batchexec.NewTestClient("http://127.0.0.1:1")
	var route, answer string
	probe := func(ctx context.Context, from, to, day string, o flights.SearchOptions) (*models.FlightSearchResult, error) {
		route = from + "-" + to
		o.SearchOverride = nil
		if _, err := flights.SearchGooglePage(ctx, closed, from, to, day, o); err != nil {
			answer = err.Error()
		}
		return &models.FlightSearchResult{}, nil
	}
	_, _ = dispatchFlightSearch(t.Context(), map[string]any{}, "HEL", "NRT", "2026-06-15", flights.SearchOptions{SearchOverride: probe})
	if route != "HEL-NRT" || answer == "" || strings.HasPrefix(answer, "not asked") {
		t.Fatalf("route %q, page answer %q; want HEL-NRT let out to Google", route, answer)
	}
}

// The flight search reply carries hack_saving, so the search asks for a
// savings pass (MIK-11544).
func TestFlightSearchToolAsksForSavings(t *testing.T) {
	wanted := false
	probe := func(ctx context.Context, _, _, _ string, _ flights.SearchOptions) (*models.FlightSearchResult, error) {
		wanted = searchctx.SavingsWanted(ctx)
		return &models.FlightSearchResult{}, nil
	}
	_, _ = dispatchFlightSearch(t.Context(), map[string]any{}, "HEL", "NRT", "2026-06-15", flights.SearchOptions{SearchOverride: probe})
	if !wanted {
		t.Fatal("the MCP flight search did not ask for a savings pass")
	}
}

// Reading a legacy watch URI is one user action: its quick price search may
// ask Google its one page (MIK-11488 RT.7).
func TestWatchResourceLetsItsRouteAskGoogle(t *testing.T) {
	before := watchSearch
	t.Cleanup(func() { watchSearch = before })
	var answer string
	watchSearch = func(ctx context.Context, from, to, day string, o flights.SearchOptions) (*models.FlightSearchResult, error) {
		if _, err := flights.SearchGooglePage(ctx, batchexec.NewTestClient("http://127.0.0.1:1"), from, to, day, o); err != nil {
			answer = err.Error()
		}
		return &models.FlightSearchResult{Success: true}, nil
	}
	_, _ = (&Server{}).readWatchResource("", "trvl://watch/HEL-NRT-2026-06-15")
	if answer == "" || strings.HasPrefix(answer, "not asked") {
		t.Fatalf("watch search page answer %q; want the request let out", answer)
	}
}
