package watch

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"time"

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
func (s *Store) Attempts() ([]Attempt, error) {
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
	all, err := s.Attempts()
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
	from, to = from.UTC(), to.UTC()
	if len(times) == 0 {
		return []Span{{From: from, To: to, State: Unknown}}, nil
	}
	raw := []Span{{From: from.Add(-1 << 62), To: times[0], State: Unknown}}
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

// attemptFor is the attempt a finished check leaves.
func attemptFor(CheckResult, time.Time) Attempt { return Attempt{} }

// recordAttempt leaves the record of one finished check. It is best effort: a
// failure to record must never fail the check.
func recordAttempt(store *Store, r CheckResult) {
	_ = store.RecordAttempt(Attempt{
		WatchID:  r.Watch.ID,
		At:       time.Now().UTC(),
		GotPrice: r.Error == nil && !r.Stale && r.NewPrice > 0,
	})
}
