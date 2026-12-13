package watch

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"time"

	bolt "go.etcd.io/bbolt"
)

// PollPriceDrops returns the price drops recorded after cursor, oldest first.
//
// watchID limits the poll to one watch; empty selects every watch in the store.
// An empty cursor means "start from now": no events, and a cursor at the
// current high-water mark. A cursor that this store did not issue is
// ErrBadCursor; an unknown watchID is ErrUnknownWatch, whatever the reason.
//
// Truncated is set when a point the cursor never covered has been evicted from
// a selected watch (per-watch cap or total cap), or when the cursor belongs to a
// sequence space the store has since rewritten. The returned cursor is then a
// fresh one at the high-water mark.
func (s *Store) PollPriceDrops(watchID, cursor string, opts PollOptions) (DropPage, error) {
	if err := s.upgradeSchemaForEvents(); err != nil {
		return DropPage{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	limit := opts.Limit
	if limit <= 0 {
		limit = defaultDropPage
	}
	var want dropCursor
	hasCursor := cursor != ""
	if hasCursor {
		c, err := parseDropCursor(cursor)
		if err != nil {
			return DropPage{}, err
		}
		if c.filter != filterTag(watchID) {
			return DropPage{}, ErrBadCursor // issued for another watch filter
		}
		want = c
	}

	if _, err := os.Stat(s.databasePath()); errors.Is(err, os.ErrNotExist) {
		return s.pollBeforeFirstPublishLocked(watchID, hasCursor)
	}
	db, err := s.openBolt(true)
	if err != nil {
		return DropPage{}, err
	}
	defer func() { _ = db.Close() }()

	var page DropPage
	err = db.View(func(tx *bolt.Tx) error {
		var verr error
		page, verr = pollDropsTx(tx, watchID, want, hasCursor, limit, opts.MaxAge)
		return verr
	})
	return page, err
}

// pollBeforeFirstPublishLocked answers a poll when the bbolt database does not
// exist yet. Watches may still live only in the legacy JSON file; there is no
// history, so there are no events. A cursor presented now was issued by a
// database that is gone: the client may have missed events.
func (s *Store) pollBeforeFirstPublishLocked(watchID string, hasCursor bool) (DropPage, error) {
	if watchID != "" {
		var legacy []Watch
		if err := loadJSON(s.watchesPath(), &legacy); err != nil {
			return DropPage{}, err
		}
		known := false
		for _, w := range legacy {
			known = known || w.ID == watchID
		}
		if !known {
			return DropPage{}, ErrUnknownWatch
		}
	}
	return DropPage{Cursor: dropCursor{filter: filterTag(watchID)}.String(), Truncated: hasCursor}, nil
}

// upgradeSchemaForEvents moves a schema-2 database to the current schema before
// the first poll, so a checker that predates the price-drop metadata refuses it
// from then on instead of silently pruning without the watermark.
func (s *Store) upgradeSchemaForEvents() error {
	if _, err := os.Stat(s.databasePath()); err != nil {
		return nil
	}
	db, err := s.openBolt(true)
	if err != nil {
		return err
	}
	old := false
	_ = db.View(func(tx *bolt.Tx) error {
		if meta := tx.Bucket(bucketMeta); meta != nil {
			old = string(meta.Get(keySchemaVersion)) == boltSchemaPrevious
		}
		return nil
	})
	_ = db.Close()
	if !old {
		return nil
	}
	return s.withBoltMutation(func(*bolt.Tx, *[]Watch) (bool, error) { return false, nil })
}

func pollDropsTx(tx *bolt.Tx, watchID string, from dropCursor, hasCursor bool, limit int, maxAge time.Duration) (DropPage, error) {
	meta := tx.Bucket(bucketMeta)
	if meta == nil {
		if watchID != "" {
			return DropPage{}, ErrUnknownWatch
		}
		return DropPage{Cursor: dropCursor{filter: filterTag(watchID)}.String(), Truncated: hasCursor}, nil
	}
	if err := validateBoltSchema(meta); err != nil {
		return DropPage{}, err
	}
	watches, err := decodeWatches(meta)
	if err != nil {
		return DropPage{}, err
	}
	byID := make(map[string]Watch, len(watches))
	for _, w := range watches {
		byID[w.ID] = w
	}
	if watchID != "" {
		if _, ok := byID[watchID]; !ok {
			return DropPage{}, ErrUnknownWatch
		}
	}
	selected := func(id string) bool {
		_, known := byID[id]
		return known && (watchID == "" || id == watchID)
	}

	now := dropCursor{instance: readInstance(meta), epoch: readEpoch(meta), seq: meta.Sequence(), filter: filterTag(watchID)}
	if !hasCursor {
		return DropPage{Cursor: now.String()}, nil
	}
	if from.instance != now.instance {
		// Issued by another database: its positions mean nothing here.
		return DropPage{Cursor: now.String(), Truncated: true}, nil
	}
	page := DropPage{}
	switch {
	case from.epoch > now.epoch:
		return DropPage{}, ErrBadCursor
	case from.epoch < now.epoch:
		// A rewrite renumbered the history after this cursor was issued. What
		// came before the rewrite cannot be told apart, so say so, and resume
		// right after it: drops committed since are still delivered.
		page.Truncated = true
		from.epoch, from.seq = now.epoch, readEpochStart(meta)
	}
	if from.seq > now.seq {
		return DropPage{}, ErrBadCursor
	}

	for id := range byID {
		if selected(id) && evictedSeq(meta, []byte(id)) > from.seq {
			page.Truncated = true
			break
		}
	}

	parent, all := tx.Bucket(bucketWatchHistory), tx.Bucket(bucketWatchAll)
	if parent == nil || all == nil {
		page.Cursor = now.String()
		return page, nil
	}
	cutoff := time.Time{}
	if maxAge > 0 {
		cutoff = time.Now().Add(-maxAge)
	}

	last := from.seq
	ac := all.Cursor()
	for k, v := ac.Seek(encodeSequence(from.seq + 1)); k != nil; k, v = ac.Next() {
		series := string(v)
		if !selected(series) {
			continue
		}
		drop, ok, err := dropAt(parent.Bucket(v), k, byID[series], now.epoch)
		if err != nil {
			return DropPage{}, err
		}
		if !ok || (!cutoff.IsZero() && drop.ObservedAt.Before(cutoff)) {
			continue
		}
		if len(page.Drops) == limit {
			page.More = true
			break
		}
		page.Drops = append(page.Drops, drop)
		last = drop.Seq
	}
	if page.More {
		page.Cursor = dropCursor{instance: now.instance, epoch: now.epoch, seq: last, filter: now.filter}.String()
	} else {
		page.Cursor = now.String()
	}
	return page, nil
}

// dropAt reports whether the point at key is a drop against the point before it
// in the same watch's history. A point with no retained predecessor is never a
// provable drop.
func dropAt(series *bolt.Bucket, key []byte, w Watch, epoch uint64) (PriceDrop, bool, error) {
	if series == nil {
		return PriceDrop{}, false, nil
	}
	var cur PricePoint
	raw := series.Get(key)
	if raw == nil {
		return PriceDrop{}, false, nil
	}
	if err := json.Unmarshal(raw, &cur); err != nil {
		return PriceDrop{}, false, fmt.Errorf("decode history point: %w", err)
	}
	c := series.Cursor()
	c.Seek(key)
	pk, praw := c.Prev()
	if pk == nil {
		return PriceDrop{}, false, nil
	}
	var prev PricePoint
	if err := json.Unmarshal(praw, &prev); err != nil {
		return PriceDrop{}, false, fmt.Errorf("decode history point: %w", err)
	}
	if !isDrop(prev, cur) {
		return PriceDrop{}, false, nil
	}
	seq := decodeSequence(key)
	return PriceDrop{
		EventID:       fmt.Sprintf("trvl-drop-%d-%d", epoch, seq),
		Seq:           seq,
		WatchID:       w.ID,
		Type:          w.Type,
		Origin:        w.Origin,
		Destination:   w.Destination,
		PreviousPrice: prev.Price,
		Price:         cur.Price,
		Currency:      cur.Currency,
		BelowGoal:     w.BelowPrice > 0 && cur.Price < w.BelowPrice && stringsEqualFoldTrimmed(w.Currency, cur.Currency),
		ObservedAt:    cur.Timestamp,
	}, true, nil
}
