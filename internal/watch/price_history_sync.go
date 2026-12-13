package watch

import (
	"bytes"
	"encoding/json"

	bolt "go.etcd.io/bbolt"
)

// syncHistoryTx brings the bbolt history in line with s.history without
// renumbering it. Adding or removing a watch rewrites the generation (withTxn
// saves everything), and the old reset-and-reappend gave every retained point a
// new sequence number, which broke the cursors and event ids price-drop clients
// hold (MIK-11113).
//
// A point already stored is matched by series and exact JSON and keeps its key.
// A stored point that s.history no longer holds is deleted (a removed watch, a
// purge), and for a watch's history that goes through the eviction watermark so
// a client that never read it is told. A point only s.history holds is appended
// with a new, higher sequence number. If a point's JSON ever round-trips
// differently it is deleted and appended again: renumbered, never lost.
func (s *Store) syncHistoryTx(tx *bolt.Tx) error {
	for _, kind := range []struct {
		parent, all []byte
		watch       bool
	}{
		{bucketWatchHistory, bucketWatchAll, true},
		{bucketRouteHistory, bucketRouteAll, false},
	} {
		parent, all := tx.Bucket(kind.parent), tx.Bucket(kind.all)

		// What is stored: series -> JSON -> keys, oldest first.
		stored := map[string]map[string][][]byte{}
		if err := parent.ForEach(func(series, value []byte) error {
			if value != nil {
				return nil
			}
			child := parent.Bucket(series)
			byRaw := map[string][][]byte{}
			if err := child.ForEach(func(key, raw []byte) error {
				byRaw[string(raw)] = append(byRaw[string(raw)], bytes.Clone(key))
				return nil
			}); err != nil {
				return err
			}
			stored[string(series)] = byRaw
			return nil
		}); err != nil {
			return err
		}

		// What should be stored: keep the match, or queue the point for append.
		kept := map[string]bool{}
		var toAppend []PricePoint
		for _, point := range s.history {
			if (point.WatchID != "") != kind.watch {
				continue
			}
			series := point.RouteKey
			if kind.watch {
				series = point.WatchID
			}
			if series == "" {
				series = "_legacy-unkeyed"
			}
			raw, err := json.Marshal(point)
			if err != nil {
				return err
			}
			if keys := stored[series][string(raw)]; len(keys) > 0 {
				kept[string(keys[0])] = true
				stored[series][string(raw)] = keys[1:]
				continue
			}
			toAppend = append(toAppend, point)
		}

		// Delete what is no longer wanted, then append what is new.
		for series, byRaw := range stored {
			for _, keys := range byRaw {
				for _, key := range keys {
					if kept[string(key)] {
						continue
					}
					if err := deleteKeyFromSeries(parent, all, []byte(series), key, kind.watch); err != nil {
						return err
					}
				}
			}
		}
		for _, point := range toAppend {
			if _, err := appendHistoryPointTx(tx, point); err != nil {
				return err
			}
		}
	}
	return nil
}
