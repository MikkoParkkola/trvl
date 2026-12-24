package main

import (
	"context"

	"github.com/MikkoParkkola/trvl/internal/flights"
)

// hacksContexts gives a `trvl hacks` run's baseline search and its detectors
// their contexts: the run is one user action with one Google page
// (MIK-11488 RT.7). The baseline gets it; the detectors' searches do not.
func hacksContexts(ctx context.Context) (base, detectors context.Context) {
	base = flights.WithGoogleGrant(ctx)
	return base, flights.WithoutGooglePage(base)
}
