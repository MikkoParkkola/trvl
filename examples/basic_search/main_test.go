package main

import (
	"context"
	"strings"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/batchexec"
	"github.com/MikkoParkkola/trvl/internal/flights"
	"github.com/MikkoParkkola/trvl/internal/models"
)

// The example's search may ask Google Flights for its page (MIK-11488 RT.7).
// Its page goes to a local port nobody listens on: a refused connection
// means the request was let out, "not asked" that it was not.
func TestExampleSearchMayAskGoogle(t *testing.T) {
	nobody := batchexec.NewTestClient("http://127.0.0.1:1")
	var googleSaid string
	onlyGoogle := func(ctx context.Context, from, to, day string, o flights.SearchOptions) (*models.FlightSearchResult, error) {
		o.SearchOverride = nil
		if _, err := flights.SearchGooglePage(ctx, nobody, from, to, day, o); err != nil {
			googleSaid = err.Error()
		}
		return &models.FlightSearchResult{Success: true}, nil
	}
	if err := run(t.Context(), nobody, flights.SearchOptions{SearchOverride: onlyGoogle}); err != nil {
		t.Fatal(err)
	}
	if googleSaid == "" || strings.HasPrefix(googleSaid, "not asked") {
		t.Fatalf("Google page answered %q; want the request let out", googleSaid)
	}
}
