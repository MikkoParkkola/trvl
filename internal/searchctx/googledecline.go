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
	cause    atomic.Value  // string: why the first decline happened
	turn     chan struct{} // one token: one Google flights request of the command at a time
}

// WithGoogleDeclineMemory returns ctx carrying a decline memory, or ctx itself
// when it already carries one (the outermost search of a command creates it,
// every search derived from that context shares it).
func WithGoogleDeclineMemory(ctx context.Context) context.Context {
	if _, ok := ctx.Value(googleDeclineKey{}).(*googleDecline); ok {
		return ctx
	}
	return WithFreshGoogleDeclineMemory(ctx)
}

// WithFreshGoogleDeclineMemory returns ctx carrying a new, undeclined memory in
// place of any it carries. A search execution that several commands share runs
// under one, so a decline recorded inside it concerns that execution only: each
// command that took part reads the outcome afterwards and records it in its own
// memory, and no command's earlier decline reaches an execution it did not start.
func WithFreshGoogleDeclineMemory(ctx context.Context) context.Context {
	memory := &googleDecline{turn: make(chan struct{}, 1)}
	memory.turn <- struct{}{}
	return context.WithValue(ctx, googleDeclineKey{}, memory)
}

// MarkGoogleDeclined records that Google declined a search of this command. The
// optional cause (the text of the first decline) is kept so a search that is
// skipped afterwards can say what happened first. It does nothing when ctx
// carries no memory.
func MarkGoogleDeclined(ctx context.Context, cause ...string) {
	d, ok := ctx.Value(googleDeclineKey{}).(*googleDecline)
	if !ok {
		return
	}
	if len(cause) > 0 && cause[0] != "" && !d.declined.Load() {
		d.cause.CompareAndSwap(nil, cause[0])
	}
	d.declined.Store(true)
}

// GoogleDeclined reports whether a search of this command was declined.
func GoogleDeclined(ctx context.Context) bool {
	d, ok := ctx.Value(googleDeclineKey{}).(*googleDecline)
	return ok && d.declined.Load()
}

// GoogleDeclineCause is the text recorded with the first decline, or "".
func GoogleDeclineCause(ctx context.Context) string {
	d, ok := ctx.Value(googleDeclineKey{}).(*googleDecline)
	if !ok {
		return ""
	}
	cause, _ := d.cause.Load().(string)
	return cause
}

// AwaitGoogleTurn waits for this command's turn to send a Google flights
// request and returns the function that gives the turn back. Held from the
// decline check until the answer is classified, it stops two searches of one
// command (two prefetches, say) from both passing the check before either has
// recorded a decline. A context with no memory has no queue: the call returns at
// once. The wait ends with ctx.
func AwaitGoogleTurn(ctx context.Context) (func(), error) {
	d, ok := ctx.Value(googleDeclineKey{}).(*googleDecline)
	if !ok {
		return func() {}, nil
	}
	select {
	case <-d.turn:
		return func() { d.turn <- struct{}{} }, nil
	case <-ctx.Done():
		return func() {}, ctx.Err()
	}
}
