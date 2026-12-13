package watch

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"slices"
	"time"

	"github.com/MikkoParkkola/trvl/internal/logredact"
	bolt "go.etcd.io/bbolt"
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
	// Gap: a period without a retained attempt for the watch, longer than
	// maxGap. The watcher may have been off, or running and not reaching the
	// watch (a round cut short, a skipped watch); the records cannot tell which.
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

var bucketCycles = []byte("cycles")

// withAttemptBucket runs fn on the attempts bucket under the store and
// cross-process locks. It touches nothing else: the watches and the price
// history are neither read nor rewritten.
func (s *Store) withAttemptBucket(fn func(b *bolt.Bucket) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.ensureDir(); err != nil {
		return fmt.Errorf("create storage dir: %w", err)
	}
	lock, err := acquireFileLock(s.lockPath())
	if err != nil {
		return err
	}
	defer releaseFileLock(lock)
	if err := s.prepareBoltLocked(); err != nil {
		return err
	}
	db, err := s.openBolt(false)
	if err != nil {
		return err
	}
	defer func() { _ = db.Close() }()
	return db.Update(func(tx *bolt.Tx) error {
		b, err := tx.CreateBucketIfNotExists(bucketCycles)
		if err != nil {
			return fmt.Errorf("create bucket %q: %w", bucketCycles, err)
		}
		return fn(b)
	})
}

// RecordAttempt appends an attempt and drops the oldest beyond the cap. Keys
// are consecutive sequence numbers, so the cap is one delete, not a count.
func (s *Store) RecordAttempt(a Attempt) error {
	return s.withAttemptBucket(func(b *bolt.Bucket) error {
		seq, err := b.NextSequence()
		if err != nil {
			return err
		}
		if err := putJSON(b, encodeSequence(seq), a); err != nil {
			return err
		}
		c := b.Cursor()
		for k, _ := c.First(); k != nil && seq-decodeSequence(k) >= uint64(maxAttemptRecords); k, _ = c.First() {
			if err := c.Delete(); err != nil {
				return err
			}
		}
		return nil
	})
}

// Attempts returns the recorded attempts, oldest first. A store that has not
// recorded one yet has none.
func (s *Store) Attempts() ([]Attempt, error) { return s.scanAttempts("") }

// scanAttempts reads the attempts, of one watch when watchID is set. The raw
// record is matched on the watch id before it is decoded, so a reader of one
// watch does not decode the whole bucket.
func (s *Store) scanAttempts(watchID string) ([]Attempt, error) {
	var needle []byte
	if watchID != "" {
		quoted, err := json.Marshal(watchID)
		if err != nil {
			return nil, err
		}
		needle = append([]byte(`"w":`), quoted...)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, err := os.Stat(s.databasePath()); errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	db, err := s.openBolt(true)
	if err != nil {
		return nil, err
	}
	defer func() { _ = db.Close() }()
	var out []Attempt
	err = db.View(func(tx *bolt.Tx) error {
		b := tx.Bucket(bucketCycles)
		if b == nil {
			return nil
		}
		return b.ForEach(func(_, v []byte) error {
			if needle != nil && !bytes.Contains(v, needle) {
				return nil
			}
			var a Attempt
			if err := json.Unmarshal(v, &a); err != nil {
				return fmt.Errorf("decode attempt: %w", err)
			}
			out = append(out, a)
			return nil
		})
	})
	return out, err
}

// CoverageGaps partitions [from, to] for one watch. Before the watch's oldest
// retained attempt nothing is known, so that stretch is Unknown, never a gap:
// an empty window, a young watch and records aged out of the cap all read the
// same way. From there, attempts no further apart than maxGap are Covered, and
// longer silence is a Gap. An attempt that got no price still counts: the
// watcher was running.
func (s *Store) CoverageGaps(watchID string, from, to time.Time, maxGap time.Duration) ([]Span, error) {
	from, to = from.UTC(), to.UTC()
	if !to.After(from) {
		return nil, nil // an empty or reversed window has no spans, with or without attempts
	}
	all, err := s.scanAttempts(watchID)
	if err != nil {
		return nil, err
	}
	var times []time.Time
	for _, a := range all {
		if a.WatchID == watchID {
			times = append(times, a.At.UTC())
		}
	}
	slices.SortFunc(times, func(a, b time.Time) int { return a.Compare(b) })
	if len(times) == 0 {
		return []Span{{From: from, To: to, State: Unknown}}, nil
	}
	raw := []Span{{From: from, To: times[0], State: Unknown}}
	for i, t := range times {
		end := to
		if i+1 < len(times) {
			end = times[i+1]
		}
		state := Covered
		if end.Sub(t) > maxGap {
			state = Gap
		}
		raw = append(raw, Span{From: t, To: end, State: state})
	}
	var out []Span
	for _, sp := range raw {
		sp.From, sp.To = laterOf(sp.From, from), earlierOf(sp.To, to)
		if !sp.To.After(sp.From) {
			continue
		}
		if n := len(out); n > 0 && out[n-1].State == sp.State && out[n-1].To.Equal(sp.From) {
			out[n-1].To = sp.To
			continue
		}
		out = append(out, sp)
	}
	return out, nil
}

func laterOf(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}
	return b
}

func earlierOf(a, b time.Time) time.Time {
	if a.Before(b) {
		return a
	}
	return b
}

var errNoRoomChecker = errors.New("room checker not configured")

// checkOnce runs the check that fits w. ran is false when nothing was
// dispatched (a room watch with no room checker), and a check that never ran
// leaves no attempt.
func checkOnce(checkCtx, webhookCtx context.Context, store *Store, checker PriceChecker, rooms RoomChecker, w Watch) (r CheckResult, ran bool) {
	switch {
	case !w.IsRoomWatch():
		return checkOneWithWebhookContext(checkCtx, webhookCtx, store, checker, w), true
	case rooms == nil:
		return CheckResult{Watch: w, Error: errNoRoomChecker}, false
	default:
		return checkRoomWithWebhookContext(checkCtx, webhookCtx, store, rooms, w), true
	}
}

// attemptFor is the attempt a finished check leaves. A usable price is a usable
// price whatever happened after it (a failed history write, say), so it does not
// depend on the result's Error; a stale answer was discarded and does not count.
func attemptFor(r CheckResult, at time.Time) Attempt {
	return Attempt{WatchID: r.Watch.ID, At: at.UTC(), GotPrice: r.NewPrice > 0 && !r.Stale}
}

// recordAttempt leaves the record of one finished check and returns the write
// error, kept apart from the provider outcome in the result: a failure to
// record must never fail the check.
func recordAttempt(store *Store, r CheckResult) error {
	err := store.RecordAttempt(attemptFor(r, time.Now()))
	if err != nil {
		slog.Warn("watch: attempt record not written", "watch_id", r.Watch.ID, "err", logredact.Err(err))
	}
	return err
}

// unreached marks the watches a cut-short round never dispatched: one result
// each, carrying the context error, and no attempt.
func unreached(results []CheckResult, rest []Watch, err error) []CheckResult {
	for _, w := range rest {
		results = append(results, CheckResult{Watch: w, Error: err})
	}
	return results
}
