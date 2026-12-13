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
// a selected watch (per-watch cap or total cap), when a history purge dropped
// points, when the age limit skipped an event, when the cursor was issued by
// another database, or when the history was rebuilt since (a new epoch). Adding
// or removing a watch does not do that: such a rewrite keeps every retained
// point's sequence number.
//
// The returned cursor depends on the page. A page that reached the end of the
// history carries a cursor at the current high-water mark, which also covers
// everything that was truncated. A page cut short by the limit (More) carries a
// cursor just after its last event, so the next poll continues from there, and
// Truncated is repeated or not by what that next poll finds.
func (s *Store) PollPriceDrops(watchID, cursor string, opts PollOptions) (DropPage, error) {
	if err := s.upgradeSchemaForEvents(cursor == ""); err != nil {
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
		// A cursor from before owners existed is the local subject's; the page
		// it earns carries a current one.
		legacyOK := opts.OwnerScoped && opts.Owner == "" && c.filter == legacyFilterTag(watchID)
		if c.filter != filterTag(watchID, opts) && !legacyOK {
			return DropPage{}, ErrBadCursor // issued for another watch filter
		}
		want = c
	}

	if _, err := os.Stat(s.databasePath()); errors.Is(err, os.ErrNotExist) {
		return s.pollBeforeFirstPublishLocked(watchID, hasCursor, opts)
	}
	db, err := s.openBolt(true)
	if err != nil {
		return DropPage{}, err
	}
	defer func() { _ = db.Close() }()

	var page DropPage
	err = db.View(func(tx *bolt.Tx) error {
		var verr error
		page, verr = pollDropsTx(tx, watchID, want, hasCursor, limit, opts)
		return verr
	})
	return page, err
}

// pollBeforeFirstPublishLocked answers a poll when the bbolt database does not
// exist yet. Watches may still live only in the legacy JSON file; there is no
// history, so there are no events. A cursor presented now was issued by a
// database that is gone: the client may have missed events.
func (s *Store) pollBeforeFirstPublishLocked(watchID string, hasCursor bool, opts PollOptions) (DropPage, error) {
	if watchID != "" {
		var legacy []Watch
		if err := loadJSON(s.watchesPath(), &legacy); err != nil {
			return DropPage{}, err
		}
		known := false
		for _, w := range legacy {
			known = known || (w.ID == watchID && (!opts.OwnerScoped || w.Owner == opts.Owner))
		}
		if !known {
			return DropPage{}, ErrUnknownWatch
		}
	}
	return DropPage{Cursor: dropCursor{filter: filterTag(watchID, opts)}.String(), Truncated: hasCursor}, nil
}

// upgradeSchemaForEvents moves a schema-2 database to the current schema before
// the first poll, so a checker that predates the price-drop metadata refuses it
// from then on instead of silently pruning without the watermark.
func (s *Store) upgradeSchemaForEvents(publishIfMissing bool) error {
	if _, err := os.Stat(s.databasePath()); err != nil {
		if publishIfMissing && errors.Is(err, os.ErrNotExist) {
			// A first cursor must come from a published database, or drops
			// committed between the first publish and the next poll would sit
			// behind a cursor that names no database.
			return s.withBoltMutation(func(*bolt.Tx, *[]Watch) (bool, error) { return false, nil })
		}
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

func pollDropsTx(tx *bolt.Tx, watchID string, from dropCursor, hasCursor bool, limit int, opts PollOptions) (DropPage, error) {
	meta := tx.Bucket(bucketMeta)
	if meta == nil {
		if watchID != "" {
			return DropPage{}, ErrUnknownWatch
		}
		return DropPage{Cursor: dropCursor{filter: filterTag(watchID, opts)}.String(), Truncated: hasCursor}, nil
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
		if opts.OwnerScoped && w.Owner != opts.Owner {
			continue // another subject's watch is not there for this poll
		}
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

	now := dropCursor{instance: readInstance(meta), epoch: readEpoch(meta), seq: meta.Sequence(), filter: filterTag(watchID, opts)}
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
	var cutoff time.Time
	if opts.HasMaxAge {
		cutoff = time.Now().Add(-opts.MaxAge)
	}

	last := from.seq
	ac := all.Cursor()
	for k, v := ac.Seek(encodeSequence(from.seq + 1)); k != nil; k, v = ac.Next() {
		series := string(v)
		if !selected(series) {
			continue
		}
		drop, ok, err := dropAt(parent.Bucket(v), k, byID[series], now.instance, now.epoch)
		if err != nil {
			return DropPage{}, err
		}
		if !ok {
			continue
		}
		if opts.HasMaxAge && drop.ObservedAt.Before(cutoff) {
			page.Truncated = true // the age limit skipped an event the client has not seen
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

// dropAt reports whether the point at key was recorded as a drop. The drop
// was decided when the point was committed (PricePoint.DropFrom), so evicting
// the point before it later changes nothing; a point written by an older build
// carries no such record and is never an event.
func dropAt(series *bolt.Bucket, key []byte, w Watch, instance string, epoch uint64) (PriceDrop, bool, error) {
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
	if cur.DropFrom <= 0 || cur.Price <= 0 {
		return PriceDrop{}, false, nil
	}
	seq := decodeSequence(key)
	return PriceDrop{
		EventID:       fmt.Sprintf("trvl-drop-%s-%d-%d", instance, epoch, seq),
		Seq:           seq,
		WatchID:       w.ID,
		Type:          w.Type,
		Origin:        w.Origin,
		Destination:   w.Destination,
		PreviousPrice: cur.DropFrom,
		Price:         cur.Price,
		Currency:      cur.Currency,
		BelowGoal:     w.BelowPrice > 0 && cur.Price < w.BelowPrice && stringsEqualFoldTrimmed(w.Currency, cur.Currency),
		ObservedAt:    cur.Timestamp,
	}, true, nil
}
