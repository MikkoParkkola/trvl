package watch

import (
	"errors"
	"time"
)

// Check attempts (MIK-10965). The price history alone cannot say why a series
// has a hole: the watcher was not running (the laptop slept, the MCP client was
// closed), or it ran and the provider gave no usable price. One record per
// attempt, written as each check finishes, lets a reader tell them apart.

// maxAttemptRecords caps the attempts kept: about six weeks of 30-minute rounds
// over roughly 100 watches (106 x 48 x 42 = 213,696). A variable so a test can
// shrink it.
var maxAttemptRecords = 250000

// Attempt is one finished check of one watch.
type Attempt struct {
	WatchID string    `json:"w"`
	At      time.Time `json:"at"`
	// GotPrice false means only that no usable price came back (an error, a
	// price of 0 or a stale answer). It does not say the market is thin.
	GotPrice bool `json:"ok"`
}

// Coverage says how well attempts cover a stretch of time.
type Coverage string

const (
	// Covered: attempts followed each other no further apart than maxGap.
	Covered Coverage = "covered"
	// Gap: no attempt for longer than maxGap; the watcher was not running.
	Gap Coverage = "gap"
	// Unknown: before the oldest retained attempt of the watch, so nothing is
	// known, in particular not that the watcher was down.
	Unknown Coverage = "unknown"
)

// Span is a stretch of time with one coverage state.
type Span struct {
	From, To time.Time
	State    Coverage
}

var errNotImplemented = errors.New("not implemented")

// RecordAttempt appends an attempt and drops the oldest beyond the cap.
func (s *Store) RecordAttempt(Attempt) error { return errNotImplemented }

// Attempts returns the recorded attempts, oldest first.
func (s *Store) Attempts() ([]Attempt, error) { return nil, errNotImplemented }

// CoverageGaps partitions [from, to] for one watch into covered, gap and
// unknown spans.
func (s *Store) CoverageGaps(watchID string, from, to time.Time, maxGap time.Duration) ([]Span, error) {
	return nil, errNotImplemented
}
