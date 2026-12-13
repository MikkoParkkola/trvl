package watch

import (
	"bytes"

	bolt "go.etcd.io/bbolt"
)

// syncHistoryTx brings the bbolt history in line with s.history without
// renumbering it. Adding or removing a watch rewrites the generation (withTxn
// saves everything), and the old reset-and-reappend gave every retained point a
// new sequence number, which broke the cursors and event ids price-drop clients
// hold (MIK-11113).
//
// A point loaded from the database carries the key it was stored under
// (PricePoint.seq) and keeps it: the key is the observation's identity, whatever
// its bytes. A stored key that no loaded point carries is deleted (a removed
// watch, a purge); for a watch's history the delete goes through the eviction
// watermark, so a client that never read the point is told. A point with no
// stored key is new and is appended with a new, higher sequence number.
func (s *Store) syncHistoryTx(tx *bolt.Tx) error {
	held := make(map[uint64]bool, len(s.history))
	for _, point := range s.history {
		if point.seq != 0 {
			held[point.seq] = true
		}
	}

	for _, kind := range []struct {
		parent, all []byte
		watch       bool
	}{
		{bucketWatchHistory, bucketWatchAll, true},
		{bucketRouteHistory, bucketRouteAll, false},
	} {
		parent, all := tx.Bucket(kind.parent), tx.Bucket(kind.all)

		// Collect first: deleting while iterating a bucket is not allowed.
		type stale struct{ series, key []byte }
		var gone []stale
		if err := parent.ForEach(func(series, value []byte) error {
			if value != nil {
				return nil
			}
			return parent.Bucket(series).ForEach(func(key, _ []byte) error {
				if !held[decodeSequence(key)] {
					gone = append(gone, stale{bytes.Clone(series), bytes.Clone(key)})
				}
				return nil
			})
		}); err != nil {
			return err
		}
		for _, g := range gone {
			if err := deleteKeyFromSeries(parent, all, g.series, g.key, kind.watch); err != nil {
				return err
			}
		}
	}

	for _, point := range s.history {
		if point.seq == 0 {
			if _, err := appendHistoryPointTx(tx, point); err != nil {
				return err
			}
		}
	}
	return nil
}
