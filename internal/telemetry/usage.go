package telemetry

// Usage counts (MIK-10352).
//
// The MCP server counts how many times each capability was called, how many
// of those found nothing, and how many failed. A process keeps its counts for
// the current UTC day in memory and replaces one small file with the whole
// aggregate after each call, so there is no append and no shared writer. The
// first send on a later day uploads completed days to the same endpoint as the
// heartbeat, as `usage` events of capability names and counts only: no query
// text, no places, no argument values.

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"path/filepath"
	"regexp"
	"runtime"
	"sync"
	"testing"
	"time"

	capabilities "github.com/MikkoParkkola/telemetry/capabilities"
)

// Outcome is how one counted call ended.
type Outcome int

const (
	// OutcomeOK is a call that returned a result.
	OutcomeOK Outcome = iota
	// OutcomeEmpty is a search that answered with no results.
	OutcomeEmpty
	// OutcomeError is a call that failed.
	OutcomeError
)

const (
	// usageRetention is how long a snapshot waits for a successful upload.
	usageRetention = 14 * 24 * time.Hour
	// usageMinInterval is the shortest gap between two send attempts: a daily
	// tick tolerates clock jitter without sending twice.
	usageMinInterval = 20 * time.Hour
	// usageClaimStale is how long an upload claim may sit untouched before a
	// later run takes it over; a send is at most usageMaxPosts requests of a few
	// seconds each, so ten minutes can never be an active send.
	usageClaimStale = 10 * time.Minute
	// usageMaxPosts bounds the requests of one send.
	usageMaxPosts = 8
	// usageMaxCount is the largest count the wire allows for one capability.
	usageMaxCount = 99999
	// usageMaxRequest is the receiver's limit for a whole request body.
	usageMaxRequest = maxPayloadSize
)

// usageConfig is everything a recorder needs from its surroundings, so a test
// can supply its own directory, clock and switches.
type usageConfig struct {
	// Dir is the usage directory.
	Dir string
	// Now is the clock.
	Now func() time.Time
	// InstallID returns the current install id, minting one if none exists.
	InstallID func() string
	// Enabled reports whether usage may be recorded and sent: a release build
	// with no opt-out.
	Enabled func() bool
	// Capabilities is the set of names that may be recorded; any other name is
	// counted as "other".
	Capabilities map[string]bool
	// Version and Runtime go in the report body, as in the heartbeat.
	Version string
	Runtime string
}

// usageSnapshot is the file a process replaces after each counted call: the
// whole aggregate for one install id on one UTC day. Seq counts publications
// from that process, so a reader can tell that snapshots only ever grow.
type usageSnapshot struct {
	InstallID string                `json:"install_id"`
	Day       string                `json:"day"`
	Nonce     string                `json:"nonce"`
	Seq       int                   `json:"seq"`
	Counts    map[string]usageCount `json:"counts"`
}

// usageCount is one capability's counts for the day.
type usageCount struct {
	Calls  int `json:"calls"`
	Empty  int `json:"empty"`
	Errors int `json:"errors"`
}

var (
	// usageSnapshotPattern names a snapshot: <day>-<16 hex>.json.
	usageSnapshotPattern = regexp.MustCompile(`^(\d{4}-\d{2}-\d{2})-([0-9a-f]{16})\.json$`)
	// usageClaimPattern names a snapshot a sender has claimed for upload: the
	// claim carries the Unix time it was taken, so staleness needs no file time.
	usageClaimPattern = regexp.MustCompile(`^(\d{4}-\d{2}-\d{2})-([0-9a-f]{16})\.json\.upload-(\d{1,12})-([0-9a-f]{16})$`)
)

// usageLastSendFile records the time of the last send attempt, and
// usageLockFile is the lock that makes taking that attempt atomic.
const (
	usageLastSendFile = "last-send"
	usageLockFile     = "send.lock"
)

// usageRecorder counts calls and sends completed days.
type usageRecorder struct {
	cfg usageConfig

	mu      sync.Mutex
	buckets map[usageKey]*usageBucket

	// sendMu lets one Send run at a time in this process.
	sendMu sync.Mutex

	// Test hooks, nil in production: before a sender renames a snapshot to
	// claim it, and after the claim succeeds (with the claim's path).
	testHookBeforeClaim func()
	testHookAfterClaim  func(claimPath string)
	// testNoIntervalGuard turns off the usageMinInterval check, so a test can
	// start two senders at once.
	testNoIntervalGuard bool
}

func newUsageRecorder(cfg usageConfig) *usageRecorder {
	return &usageRecorder{cfg: cfg}
}

// usageBucket is one process's counts for one install id on one day.
type usageBucket struct {
	nonce  string
	seq    int
	counts map[string]usageCount
}

// usageKey names a bucket: counts under one install id never mix with another's.
type usageKey struct {
	installID string
	day       string
}

// Record counts one call of capability with its outcome and replaces the
// snapshot file for the current day. It does nothing when usage is off or there
// is no install id; a failed write is repaired by the next call, which writes
// the whole aggregate again.
func (r *usageRecorder) Record(capability string, outcome Outcome) {
	if r.cfg.Enabled == nil || !r.cfg.Enabled() {
		return
	}
	id := r.cfg.InstallID()
	if id == "" {
		return
	}
	key := usageKey{installID: id, day: r.cfg.Now().UTC().Format(dayLayout)}

	r.mu.Lock()
	defer r.mu.Unlock()
	name := capability
	if !r.cfg.Capabilities[name] {
		name = "other"
	}
	// A day that is over is final in memory; its file stays for the sender.
	for k := range r.buckets {
		if k.day != key.day {
			delete(r.buckets, k)
		}
	}
	if r.buckets == nil {
		r.buckets = map[usageKey]*usageBucket{}
	}
	b := r.buckets[key]
	if b == nil {
		nonce, err := randomHex(8)
		if err != nil {
			return
		}
		b = &usageBucket{nonce: nonce, counts: map[string]usageCount{}}
		r.buckets[key] = b
	}
	c := b.counts[name]
	c.Calls++
	switch outcome {
	case OutcomeEmpty:
		c.Empty++
	case OutcomeError:
		c.Errors++
	}
	b.counts[name] = c
	b.seq++
	data, err := json.Marshal(usageSnapshot{InstallID: id, Day: key.day, Nonce: b.nonce, Seq: b.seq, Counts: b.counts})
	if err != nil {
		return
	}
	root := openUsageRoot(r.cfg.Dir)
	if root == nil {
		return // not a private directory of ours: usage is skipped
	}
	defer func() { _ = root.Close() }()
	// No directory fsync here: this runs on every call, and a power loss can at
	// worst revert to the previous snapshot of the same day.
	_ = writeAtomic(root, key.day+"-"+b.nonce+".json", data)
}

// randomHex returns n random bytes as hex.
func randomHex(n int) (string, error) {
	buf := make([]byte, n)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}

// usageEnabled is the one rule for whether usage may record and send: the
// heartbeat's own opt-outs (so every switch that stops the heartbeat stops
// usage too) and a platform where privacy can be verified. The production
// recorder applies the test-binary suppression on top, separately.
func usageEnabled(version, goos string) bool {
	return usagePlatformOK(goos) && !suppressedExceptTest(version)
}

// usageURL is where usage reports go: the heartbeat's endpoint, override
// included, because usage is part of the same daily report.
func usageURL() string {
	return endpoint()
}

// runUsageTick calls send once at start and then on every tick, until ctx is
// done; a ctx already done sends nothing. It sends usage only, never a
// heartbeat.
func runUsageTick(ctx context.Context, ticks <-chan time.Time, send func()) {
	if ctx.Err() != nil {
		return
	}
	send()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticks:
			if ctx.Err() != nil {
				return
			}
			send()
		}
	}
}

// The process-wide recorder, set by ConfigureUsage. Until then, and in any
// process that never configures it, recording and sending do nothing.
var (
	usageDefaultMu sync.Mutex
	usageDefault   *usageRecorder
)

func defaultUsageRecorder() *usageRecorder {
	usageDefaultMu.Lock()
	defer usageDefaultMu.Unlock()
	return usageDefault
}

// usagePlatformOK reports whether usage may run on goos. Usage counts are
// personal, and on Windows this package cannot verify that the usage directory
// and its files are private (ownership and access there are ACLs; see
// ownedPrivate), so usage is off there: nothing recorded, nothing sent. The
// heartbeat is unaffected.
// ponytail: Windows skips usage outright; an ACL check on the usage directory
// is the upgrade path that would let it run there.
func usagePlatformOK(goos string) bool {
	return goos != "windows"
}

// ConfigureUsage sets the build version that decides whether usage is recorded
// and sent. The names it may record are the approved list the shared
// telemetry contract module carries;
// any other name is counted as "other". Call it at start; a later call replaces
// the earlier one.
func ConfigureUsage(version string) {
	dir, err := cacheDir()
	if err != nil {
		return
	}
	r := newUsageRecorder(usageConfig{
		Dir: filepath.Join(dir, "usage"),
		Now: time.Now,
		InstallID: func() string {
			id, _ := installIdentity(dir, time.Now())
			return id
		},
		// A test binary never writes; otherwise the one usageEnabled rule decides.
		Enabled:      func() bool { return !testing.Testing() && usageEnabled(version, runtime.GOOS) },
		Capabilities: capabilities.ApprovedSet(),
		Version:      version,
		Runtime:      runtime.GOOS + "/" + runtime.GOARCH + "/" + runtime.Version(),
	})
	usageDefaultMu.Lock()
	usageDefault = r
	usageDefaultMu.Unlock()
}

// RecordUsage counts one call of a capability.
func RecordUsage(capability string, outcome Outcome) {
	if r := defaultUsageRecorder(); r != nil {
		r.Record(capability, outcome)
	}
}

// SendUsage uploads completed days of usage, at most once in usageMinInterval.
// A failure is swallowed: usage never reaches the product path.
func SendUsage(ctx context.Context) {
	if r := defaultUsageRecorder(); r != nil {
		_ = r.Send(ctx, usageURL(), nil)
	}
}

// StartUsageTick sends usage now and then once a day until ctx is done, for a
// process that stays up for days.
func StartUsageTick(ctx context.Context) {
	go func() {
		ticker := time.NewTicker(24 * time.Hour)
		defer ticker.Stop()
		runUsageTick(ctx, ticker.C, func() { SendUsage(ctx) })
	}()
}
