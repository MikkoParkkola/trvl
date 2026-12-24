// Example: search flights from Helsinki to Barcelona
package main

import (
	"context"
	"fmt"
	"time"

	"github.com/MikkoParkkola/trvl/internal/batchexec"
	"github.com/MikkoParkkola/trvl/internal/flights"
)

func main() {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := run(ctx, batchexec.NewClient(), flights.SearchOptions{}); err != nil {
		fmt.Printf("Error: %v\n", err)
	}
}

// run searches Helsinki to Barcelona and prints the first five flights. The
// search is one user action, so it may ask Google Flights for one page.
func run(ctx context.Context, client *batchexec.Client, opts flights.SearchOptions) error {
	result, err := flights.SearchFlightsWithClient(flights.WithGoogleGrant(ctx), client, "HEL", "BCN", "2026-07-01", opts)
	if err != nil {
		return err
	}

	fmt.Printf("Found %d flights\n", result.Count)
	for i, f := range result.Flights {
		if i >= 5 {
			break
		}
		fmt.Printf("  %s %.0f — %s %s (%d stops)\n", f.Currency, f.Price, f.Legs[0].Airline, f.Legs[0].FlightNumber, f.Stops)
	}
	return nil
}
