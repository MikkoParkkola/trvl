package flights

import "context"

// WithGoogleGrant gives a user action its one Google results page
// (MIK-11488 RT.7). Stub: the behaviour comes after the failing tests.
func WithGoogleGrant(ctx context.Context) context.Context { return ctx }
