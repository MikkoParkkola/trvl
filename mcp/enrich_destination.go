package mcp

import (
	"context"

	"github.com/MikkoParkkola/trvl/internal/destinations"
	"github.com/MikkoParkkola/trvl/internal/models"
)

// destinationEnricher resolves best-effort destination intelligence. It is a
// seam so tests can substitute a fast stub instead of hitting live APIs.
var destinationEnricher = destinations.GetDestinationInfo

// enrichDestination fetches best-effort destination intelligence (weather,
// safety, public holidays, currency, country facts) for a known location.
//
// This is the shared "nice to have" attachment that puts enrichment on the
// default search paths: a plain hotel search returns it inline, with no extra
// switch to set. Every failure (bad geocode, slow API, cancelled context) leaves the core search
// result untouched and returns a placeholder whose Note says the section is unavailable, so a
// missing section is never silent.
//
// Context-gated: an empty location yields nil (no destination, no enrichment).
//
// Handlers call it before their search and stop it when they return; see
// destinations.StartEnrich.
func enrichDestination(ctx context.Context, location string, dates models.DateRange) (wait func() *models.DestinationInfo, stop context.CancelFunc) {
	return destinations.StartEnrich(ctx, location, dates, destinationEnricher)
}
