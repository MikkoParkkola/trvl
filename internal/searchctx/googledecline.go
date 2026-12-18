package searchctx

import (
	"context"
	"sync/atomic"
)

// One search command (a CLI call, an MCP tool call) can run many Google flights
// searches: the asked one, the legs of a round trip, the detectors of a savings
// pass, an opt-in prefetch. When Google declines one of them, the rest of the
// command must not ask again (MIK-11488). This marker is that memory. It lives
// in the context, so it is exactly as wide as the command and no wider: it never
// reaches another process or another command, unlike the shared cooldown.

type googleDeclineKey struct{}

type googleDecline struct {
	declined atomic.Bool
}

// WithGoogleDeclineMemory returns ctx carrying a decline memory, or ctx itself
// when it already carries one (the outermost search of a command creates it,
// every search derived from that context shares it).
func WithGoogleDeclineMemory(ctx context.Context) context.Context {
	if _, ok := ctx.Value(googleDeclineKey{}).(*googleDecline); ok {
		return ctx
	}
	return context.WithValue(ctx, googleDeclineKey{}, &googleDecline{})
}

// MarkGoogleDeclined records that Google declined a search of this command. It
// does nothing when ctx carries no memory.
func MarkGoogleDeclined(ctx context.Context) {
	if d, ok := ctx.Value(googleDeclineKey{}).(*googleDecline); ok {
		d.declined.Store(true)
	}
}

// GoogleDeclined reports whether a search of this command was declined.
func GoogleDeclined(ctx context.Context) bool {
	d, ok := ctx.Value(googleDeclineKey{}).(*googleDecline)
	return ok && d.declined.Load()
}
