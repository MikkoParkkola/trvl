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
	"net/http"
	"regexp"
	"sync"
	"time"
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
	// usageClaimPattern names a snapshot a sender has claimed for upload.
	usageClaimPattern = regexp.MustCompile(`^(\d{4}-\d{2}-\d{2})-([0-9a-f]{16})\.json\.upload-([0-9a-f]{16})$`)
)

// usageLastSendFile records the time of the last send attempt.
const usageLastSendFile = "last-send"

// usageRecorder counts calls and sends completed days.
type usageRecorder struct {
	cfg usageConfig

	mu sync.Mutex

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

// Record counts one call of capability with its outcome and replaces the
// snapshot file for the current day.
func (r *usageRecorder) Record(capability string, outcome Outcome) {}

// Send uploads completed days to url and returns when done or on the first
// failure. A nil client means a default one with the heartbeat's timeout.
func (r *usageRecorder) Send(ctx context.Context, url string, client *http.Client) error {
	return nil
}

// usageEnabled reports whether a build of this version may record and send
// usage: the heartbeat's own rule, so every opt-out that stops the heartbeat
// stops usage too.
func usageEnabled(version string) bool {
	return true
}

// usageURL is where usage reports go: the heartbeat's endpoint, override
// included.
func usageURL() string {
	return ""
}

// runUsageTick calls send once at start and then on every tick, until ctx is
// done. It sends usage only, never a heartbeat.
func runUsageTick(ctx context.Context, ticks <-chan time.Time, send func()) {}

// ConfigureUsage sets the build version that decides whether usage is recorded
// and sent, and the capability names it may record. Call it once at start.
func ConfigureUsage(version string, capabilities []string) {}

// RecordUsage counts one call of a capability.
func RecordUsage(capability string, outcome Outcome) {}

// SendUsage uploads completed days of usage, at most once in usageMinInterval.
func SendUsage(ctx context.Context) {}

// StartUsageTick sends usage now and then once a day until ctx is done, for a
// process that stays up for days.
func StartUsageTick(ctx context.Context) {}
