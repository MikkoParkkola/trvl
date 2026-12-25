package flights

import (
	"context"
	"time"

	"github.com/MikkoParkkola/trvl/internal/batchexec"
	"github.com/MikkoParkkola/trvl/internal/models"
	"github.com/MikkoParkkola/trvl/internal/searchctx"
)

// MIK-11488 parts 1 and 5: what a Google row without fares tells the user.

// partOfAnotherSearch reports a search that runs as part of a search the user
// asked for, the cases googleEligible excludes apart from a missing grant.
func partOfAnotherSearch(ctx context.Context) bool {
	return prefetchDisabled(ctx) || inDateSweep(ctx) || inRoundTripLeg(ctx) ||
		searchctx.InSavingsPass(ctx) || ctx.Value(notPrimaryKey{}) != nil
}

// googleMissLink is the exact Google Flights page trvl asks for this search:
// the action's list page for a pair searched from an airport list, else the
// page for this one search (one-way or round trip).
func googleMissLink(ctx context.Context, origin, dest, date string, opts SearchOptions) string {
	if p := listPageOf(ctx); p != nil && p.url != "" && p.date == date && p.returnDate == opts.ReturnDate {
		return p.url
	}
	return GooglePageURL(origin, dest, date, opts)
}

// googleMissNote is the fix hint and retry_after of a Google row without
// fares: when Google can be asked again (date and clock time in loc, and
// retry_after in UTC, both rounded up to the whole second so nobody asks
// early), whether Google named that time or it is trvl's own pause, and
// the page to open in a browser. A zero until means no pause holds: only the
// link.
func googleMissNote(until time.Time, named bool, link string, loc *time.Location) (hint, retryAfter string) {
	open := "open this search in your browser: " + link
	if until.IsZero() {
		return open, ""
	}
	if f := until.Truncate(time.Second); f.Before(until) {
		until = f.Add(time.Second)
	}
	who := "trvl's own pause"
	if named {
		who = "the time Google named"
	}
	return "Google can be asked again after " + until.In(loc).Format("2006-01-02 15:04:05 MST") + " (" + who + "); " + open,
		until.UTC().Format(time.RFC3339)
}

// noteGoogleMiss fills the fix hint and retry_after of a Google row whose
// search got no Google fares: refused, failed, or not asked. The note belongs
// on the search the user asked for, once, so there is none for a search that
// is only a part of it (a round-trip leg, a savings-pass search, a date-sweep
// day, a prefetch, any search marked not primary) or whose page went to
// another search of the same action (that one carries it). A search with no
// grant at all keeps it: the link is its way to Google. A pair the list page
// answered without a row for it is not a miss: Google was asked and served.
func noteGoogleMiss(ctx context.Context, st *models.ProviderStatus, client *batchexec.Client, googleErr error, origin, dest, date string, opts SearchOptions) {
	if partOfAnotherSearch(ctx) || pageAllowanceSpent(googleErr) || isListSkip(googleErr) || st.FixHint != "" {
		return
	}
	var until time.Time
	var named bool
	if client != nil {
		until, named = client.FlightsPause(time.Now())
	}
	if soon := pageTooSoon(googleErr); soon != nil && soon.Next.After(until) {
		until, named = soon.Next, false
	}
	st.FixHint, st.RetryAfter = googleMissNote(until, named, googleMissLink(ctx, origin, dest, date, opts), time.Local)
	st.FixHintCode = models.FixHintGoogleRetryLink
}
