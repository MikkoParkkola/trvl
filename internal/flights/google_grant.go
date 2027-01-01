package flights

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"sync/atomic"

	"github.com/MikkoParkkola/trvl/internal/batchexec"
	"github.com/MikkoParkkola/trvl/internal/searchctx"
)

// One Google results page per user action (MIK-11488 RT.7). Google answered a
// second page 2.6 s after the first with its bot check, and one one-way search
// with its savings pass once sent eight. So the outermost boundary of a user
// action (a CLI command, an MCP tool call, a composite entry) creates one
// grant, and only that action's primary query may spend it, once.

// googleGrant is shared by every search of one user action. id is unique in
// the process for its whole life, unlike an address the runtime may reuse.
type googleGrant struct {
	spent atomic.Bool
	id    uint64
}

var grantSeq atomic.Uint64

func newGoogleGrant() *googleGrant { return &googleGrant{id: grantSeq.Add(1)} }

func grantOf(ctx context.Context) *googleGrant {
	g, _ := ctx.Value(googleGrantKey{}).(*googleGrant)
	return g
}

type googleGrantKey struct{}

// WithGoogleGrant gives a user action its one Google results page. A context
// that already carries a grant keeps it: a nested call never gets a fresh one.
func WithGoogleGrant(ctx context.Context) context.Context {
	if _, ok := ctx.Value(googleGrantKey{}).(*googleGrant); ok {
		return ctx
	}
	return context.WithValue(ctx, googleGrantKey{}, newGoogleGrant())
}

type notPrimaryKey struct{}

// withNotPrimary marks a search of a composite action that is not the one
// the user named first: it may not spend the action's grant.
func withNotPrimary(ctx context.Context) context.Context {
	return context.WithValue(ctx, notPrimaryKey{}, struct{}{})
}

// WithoutGooglePage marks a search of a composite command that is not the
// user's own: it asks Google Flights no page, and its Google status says so.
// The command's own search keeps the action's one page (MIK-11488 RT.7).
func WithoutGooglePage(ctx context.Context) context.Context { return withNotPrimary(ctx) }

// googleEligible is the one rule for who may ask Google's results page: a
// context with a grant, and none of the nested marks (prefetch, a date-sweep
// day, a round-trip leg, the savings pass, or a non-primary search).
func googleEligible(ctx context.Context) bool {
	if _, ok := ctx.Value(googleGrantKey{}).(*googleGrant); !ok {
		return false
	}
	return !prefetchDisabled(ctx) && !inDateSweep(ctx) && !inRoundTripLeg(ctx) &&
		!searchctx.InSavingsPass(ctx) && ctx.Value(notPrimaryKey{}) == nil
}

// claimGooglePage spends the action's grant; true only for the first claim
// of an eligible caller.
func claimGooglePage(ctx context.Context) bool {
	g, ok := ctx.Value(googleGrantKey{}).(*googleGrant)
	return ok && googleEligible(ctx) && g.spent.CompareAndSwap(false, true)
}

// grantID names the action whose grant a context carries ("" for none), so
// two actions never share one search worker: a worker that ran with a spent
// grant must not serve another action's fresh primary. Immutable per context.
func grantID(ctx context.Context) string {
	if g := grantOf(ctx); g != nil {
		return strconv.FormatUint(g.id, 10)
	}
	return ""
}

// alternativesNotAskedNote is the stated limitation of a search whose savings
// pass ran: its alternatives were priced without Google (MIK-11488 RT.7).
const alternativesNotAskedNote = "Google Flights was not asked"

// errGoogleNotAsked is a page the action's one-page allowance did not send.
var errGoogleNotAsked = errors.New("not asked: one Google page per search")

// noGrantNote is the Google status of a search whose user action carries no
// grant: a kind of search not yet given its one page (MIK-11488 RT.7).
const noGrantNote = "not asked: this kind of search does not ask Google yet"

// pageNotSent reports a results page trvl did not send, for a reason err
// states: the action's one page was used, the list page does not hold the
// pair, or another page went out too short a time ago. None is a Google failure.
func pageNotSent(err error) bool {
	return pageAllowanceSpent(err) || isListSkip(err) || pageTooSoon(err) != nil
}

// pageTooSoon returns err as a page that could not wait for its turn, or nil.
func pageTooSoon(err error) *batchexec.PageTooSoonError {
	var soon *batchexec.PageTooSoonError
	errors.As(err, &soon)
	return soon
}

// googleSkipNote is the Google status text of a search that did not ask:
// empty when another note already says why (a date sweep's range note).
func googleSkipNote(ctx context.Context, err error) string {
	switch {
	case isListSkip(err), pageTooSoon(err) != nil:
		return err.Error()
	case inRoundTripLeg(ctx):
		return roundTripLegNote
	case pageAllowanceSpent(err), ctx.Value(notPrimaryKey{}) != nil, searchctx.InSavingsPass(ctx):
		return errGoogleNotAsked.Error()
	case ctx.Value(googleGrantKey{}) == nil && !inDateSweep(ctx) && !prefetchDisabled(ctx):
		return noGrantNote
	}
	return ""
}

// pageAllowanceSpent reports err as that allowance, not a Google failure.
func pageAllowanceSpent(err error) bool { return errors.Is(err, errGoogleNotAsked) }

// errNoSourceAsked is a search in which every source was skipped: nothing
// failed. A round trip still counts it as a leg error when no row is left
// (a known limit, kept because a failed native provider then still reads
// as a failed search).
var errNoSourceAsked = errors.New("no flight source was asked: every source was skipped for this search")

// noSourceAsked is errNoSourceAsked with the reason Google was not asked, when
// another page went out too short a time ago.
func noSourceAsked(googleErr error) error {
	if soon := pageTooSoon(googleErr); soon != nil {
		return fmt.Errorf("%w; google flights %w", errNoSourceAsked, soon)
	}
	return errNoSourceAsked
}
