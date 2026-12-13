package watch

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	bolt "go.etcd.io/bbolt"
)

// Price drops as events (MIK-11113). The watch checker records every
// observation in the bbolt history under a sequence number taken from the meta
// bucket inside the writing transaction; bbolt has one writer at a time, so
// sequence order is commit order and an observation cannot commit "late" behind
// one that was already delivered. The cursor and the event id are built from
// that sequence. Nothing here searches providers: an event exists only after a
// watch checker has recorded the lower price.

var (
	// ErrBadCursor is returned for a cursor this store did not issue.
	ErrBadCursor = errors.New("price-drop cursor is not valid")
	// ErrUnknownWatch is returned for a watch id the store does not hold.
	ErrUnknownWatch = errors.New("watch not found")

	keyEpoch      = []byte("epoch")
	keyEpochStart = []byte("epoch-start")
	keyInstance   = []byte("instance")
)

const (
	// dropEpsilonPct is the relative fall below which two observations count as
	// the same price. It is the store's existing duplicate-observation epsilon.
	dropEpsilonPct = observationEpsilonPct
	// defaultDropPage is how many events one poll returns at most.
	defaultDropPage = 100
	cursorPrefix    = "v1"
)

// PollOptions bounds one poll.
type PollOptions struct {
	// Limit caps the events returned; zero means defaultDropPage.
	Limit int
	// MaxAge skips events observed longer ago than this, when HasMaxAge is set.
	// A supplied zero is an age (nothing older than now), not "no limit"; a
	// poll whose cutoff skips an event reports Truncated.
	MaxAge    time.Duration
	HasMaxAge bool
	// Owner limits the poll to one owner's watches ("" is the local subject)
	// when OwnerScoped is set. Without it every watch is visible, which is what
	// the checker and other internal callers want.
	Owner       string
	OwnerScoped bool
}

// PriceDrop is one recorded observation priced lower than the one before it.
type PriceDrop struct {
	EventID       string
	Seq           uint64
	WatchID       string
	Type          string
	Origin        string
	Destination   string
	PreviousPrice float64
	Price         float64
	Currency      string
	BelowGoal     bool
	ObservedAt    time.Time
}

// DropPage is the result of one poll.
type DropPage struct {
	Drops []PriceDrop
	// Cursor is where the next poll resumes.
	Cursor string
	// Truncated is true when events this cursor never saw may have been evicted,
	// or when the cursor belongs to a sequence space that no longer exists.
	Truncated bool
	// More is true when events remain beyond this page.
	More bool
}

// dropCursor is the position a poll resumes from. It names the database it was
// issued by (instance), the sequence space within it (epoch), the position
// (seq) and the watch filter it was issued for (filter), so a cursor can be
// refused or called stale when any of those do not match.
type dropCursor struct {
	instance string
	epoch    uint64
	seq      uint64
	filter   string
}

func (c dropCursor) String() string {
	raw := fmt.Sprintf("%s.%s.%d.%d.%s", cursorPrefix, c.instance, c.epoch, c.seq, c.filter)
	return base64.RawURLEncoding.EncodeToString([]byte(raw))
}

func parseDropCursor(s string) (dropCursor, error) {
	raw, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil {
		return dropCursor{}, ErrBadCursor
	}
	parts := strings.Split(string(raw), ".")
	if len(parts) != 5 || parts[0] != cursorPrefix {
		return dropCursor{}, ErrBadCursor
	}
	epoch, err1 := strconv.ParseUint(parts[2], 10, 64)
	seq, err2 := strconv.ParseUint(parts[3], 10, 64)
	if err1 != nil || err2 != nil {
		return dropCursor{}, ErrBadCursor
	}
	return dropCursor{instance: parts[1], epoch: epoch, seq: seq, filter: parts[4]}, nil
}

// legacyFilterTag is the fingerprint cursors carried before owners existed.
func legacyFilterTag(watchID string) string {
	sum := sha256.Sum256([]byte(watchID))
	return hex.EncodeToString(sum[:4])
}

// filterTag is a short fingerprint of the watch filter a cursor was issued for:
// the watch id and, when the poll is scoped, the owner.
func filterTag(watchID string, opts PollOptions) string {
	scope := "*"
	if opts.OwnerScoped {
		scope = "o:" + opts.Owner
	}
	sum := sha256.Sum256([]byte(watchID + "\x00" + scope))
	return hex.EncodeToString(sum[:4])
}

// readInstance is the random id created with the database.
func readInstance(meta *bolt.Bucket) string {
	return string(meta.Get(keyInstance))
}

// ensureInstanceTx gives the database an id the first time a build that knows
// about price-drop cursors writes to it.
func ensureInstanceTx(meta *bolt.Bucket) error {
	if len(meta.Get(keyInstance)) > 0 {
		return nil
	}
	buf := make([]byte, 8)
	if _, err := rand.Read(buf); err != nil {
		return err
	}
	return meta.Put(keyInstance, []byte(hex.EncodeToString(buf)))
}

func evictKey(series []byte) []byte { return append([]byte("evict:"), series...) }

// markEvictedTx records the highest sequence evicted from a watch's history.
func markEvictedTx(tx *bolt.Tx, series []byte, seq uint64) error {
	meta := tx.Bucket(bucketMeta)
	if meta == nil {
		return nil
	}
	if cur := meta.Get(evictKey(series)); len(cur) == 8 && binary.BigEndian.Uint64(cur) >= seq {
		return nil
	}
	return meta.Put(evictKey(series), encodeSequence(seq))
}

func evictedSeq(meta *bolt.Bucket, series []byte) uint64 {
	if v := meta.Get(evictKey(series)); len(v) == 8 {
		return binary.BigEndian.Uint64(v)
	}
	return 0
}

func readEpoch(meta *bolt.Bucket) uint64 {
	if v := meta.Get(keyEpoch); len(v) == 8 {
		return binary.BigEndian.Uint64(v)
	}
	return 0
}

// readEpochStart is the highest sequence the latest rewrite assigned.
func readEpochStart(meta *bolt.Bucket) uint64 {
	if v := meta.Get(keyEpochStart); len(v) == 8 {
		return binary.BigEndian.Uint64(v)
	}
	return 0
}

// bumpEpochTx starts a new sequence space. A full rewrite of the history
// renumbers every retained point, so cursors from before it mean nothing.
func bumpEpochTx(meta *bolt.Bucket) error {
	return meta.Put(keyEpoch, encodeSequence(readEpoch(meta)+1))
}

func isDrop(prev, cur PricePoint) bool {
	if prev.Price <= 0 || cur.Price <= 0 || !stringsEqualFoldTrimmed(prev.Currency, cur.Currency) {
		return false
	}
	return cur.Price < prev.Price*(1-dropEpsilonPct)
}
