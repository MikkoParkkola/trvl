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

// A check round leaves one small record (MIK-10965). The price history alone
// cannot say why a series has a hole: the watcher process was not running (the
// laptop slept, the MCP client was closed) or a round ran and the provider gave
// no price. The records let a reader tell the two apart.

var bucketCycles = []byte("cycles")

// maxCycleRecords caps the cycles bucket: about six weeks of 30-minute rounds.
// A variable so a test can shrink it.
var maxCycleRecords = 2000

// CycleRecord is one check round.
type CycleRecord struct {
	At      time.Time `json:"at"`
	Checked int       `json:"checked"`
	// Failed lists the watches that gave no price this round: an error, a price
	// of 0, a stale answer, or never reached before the round ran out of time.
	Failed []string `json:"failed,omitempty"`
}

// Interval is a stretch of time.
type Interval struct{ From, To time.Time }

// RecordCycle appends a round record and drops the oldest beyond the cap.
func (s *Store) RecordCycle(r CycleRecord) error {
	return s.withBoltMutation(func(tx *bolt.Tx, _ *[]Watch) (bool, error) {
		b, err := tx.CreateBucketIfNotExists(bucketCycles)
		if err != nil {
			return false, fmt.Errorf("create bucket %q: %w", bucketCycles, err)
		}
		seq, err := b.NextSequence()
		if err != nil {
			return false, err
		}
		if err := putJSON(b, encodeSequence(seq), r); err != nil {
			return false, err
		}
		count := 0
		_ = b.ForEach(func(_, _ []byte) error { count++; return nil })
		c := b.Cursor()
		for excess := count - maxCycleRecords; excess > 0; excess-- {
			k, _ := c.First()
			if k == nil {
				break
			}
			if err := c.Delete(); err != nil {
				return false, err
			}
		}
		return false, nil
	})
}

// Cycles returns the recorded rounds, oldest first. A store that has not
// recorded a round yet has none.
func (s *Store) Cycles() ([]CycleRecord, error) {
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
	var out []CycleRecord
	err = db.View(func(tx *bolt.Tx) error {
		b := tx.Bucket(bucketCycles)
		if b == nil {
			return nil
		}
		return b.ForEach(func(_, v []byte) error {
			var r CycleRecord
			if err := json.Unmarshal(v, &r); err != nil {
				return fmt.Errorf("decode cycle record: %w", err)
			}
			out = append(out, r)
			return nil
		})
	})
	return out, err
}

// CoverageGaps returns the stretches of [from, to] in which no round ran for
// longer than maxGap: the watcher was not running. A round that found no price
// still counts as a round, so a thin market is not a gap.
func (s *Store) CoverageGaps(from, to time.Time, maxGap time.Duration) ([]Interval, error) {
	rounds, err := s.Cycles()
	if err != nil {
		return nil, err
	}
	marks := []time.Time{from}
	for _, r := range rounds {
		if !r.At.Before(from) && !r.At.After(to) {
			marks = append(marks, r.At)
		}
	}
	marks = append(marks, to)
	slices.SortFunc(marks, func(a, b time.Time) int { return a.Compare(b) })
	var gaps []Interval
	for i := 1; i < len(marks); i++ {
		if marks[i].Sub(marks[i-1]) > maxGap {
			gaps = append(gaps, Interval{From: marks[i-1], To: marks[i]})
		}
	}
	return gaps, nil
}

// recordRound leaves the record of a round over watches. It is best effort: a
// failure to record must never fail the check.
func recordRound(store *Store, watches []Watch, results []CheckResult) {
	if len(watches) == 0 {
		return
	}
	priced := make(map[string]bool, len(results))
	for _, r := range results {
		if r.Error == nil && !r.Stale && r.NewPrice > 0 {
			priced[r.Watch.ID] = true
		}
	}
	rec := CycleRecord{At: time.Now().UTC(), Checked: len(watches)}
	for _, w := range watches {
		if !priced[w.ID] {
			rec.Failed = append(rec.Failed, w.ID)
		}
	}
	_ = store.RecordCycle(rec)
}
