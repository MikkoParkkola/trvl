package main

import "context"

// hacksContexts gives a `trvl hacks` run's baseline search and its detectors
// their contexts: the run is one user action with one Google page
// (MIK-11488 RT.7).
func hacksContexts(ctx context.Context) (base, detectors context.Context) {
	return ctx, ctx
}
