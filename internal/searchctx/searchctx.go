// Package searchctx carries search-scoped context: request values detached
// from the caller's cancel signal, and the savings-pass marker and memo that
// flights and ground share.
package searchctx

import (
	"context"
	"strconv"
	"time"
)

// DetachedWithin preserves values from ctx while detaching cancellation fan-out.
// The returned context is bounded only by max so one short-lived caller cannot
// shrink a shared singleflight execution for every joined caller.
func DetachedWithin(ctx context.Context, max time.Duration) (context.Context, context.CancelFunc) {
	detached := context.WithoutCancel(ctx)
	return context.WithTimeout(detached, max)
}

// CommandLimit is how long one trip search may take, in the terminal and
// through MCP alike.
const CommandLimit = 60 * time.Second

// ForCaller is the key and the time of a run that ctx's caller may share. A
// caller with less time left than max gets a run that ends with it, shared
// only with callers that end at the same moment: the run then answers with
// what it found, and nobody with more time is cut short.
func ForCaller(ctx context.Context, key string, max time.Duration) (string, time.Duration) {
	end, ok := ctx.Deadline()
	if !ok {
		return key, max
	}
	// Up to a second short is no shorter: UntilAnswer ends the run's search
	// earlier than that.
	if left := time.Until(end); left < max-time.Second {
		return key + "|until " + strconv.FormatInt(end.UnixNano(), 10), left
	}
	return key, max
}

// UntilAnswer is ctx for waiting on sources. It ends shortly before ctx does,
// at most 2 seconds, so what the quick sources found still reaches a caller
// that gives up when ctx ends.
func UntilAnswer(ctx context.Context) (context.Context, context.CancelFunc) {
	end, ok := ctx.Deadline()
	if !ok {
		return context.WithCancel(ctx)
	}
	return context.WithDeadline(ctx, end.Add(-min(2*time.Second, time.Until(end)/10)))
}
