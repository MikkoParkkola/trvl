package telemetry

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// usageReportBody is one `usage` request body. It carries the heartbeat's own
// fields plus the day, the sending process's nonce and a chunk of the counts.
type usageReportBody struct {
	Project    string `json:"project"`
	Event      string `json:"event"`
	Version    string `json:"version"`
	Runtime    string `json:"runtime"`
	InstallID  string `json:"install_id"`
	UsageDay   string `json:"usage_day"`
	UsageNonce string `json:"usage_nonce"`
	Usage      string `json:"usage"`
}

// usageInvalidBody is the receiver's exact answer to a report it will never
// accept; it is the one response that drops a file.
const usageInvalidBody = "usage_invalid"

// clampUsage brings a count within what the wire allows: calls to 99999, then
// empty to at most calls, then errors to at most calls minus empty.
func clampUsage(c usageCount) usageCount {
	c.Calls = max(0, min(c.Calls, usageMaxCount))
	c.Empty = max(0, min(c.Empty, c.Calls))
	c.Errors = max(0, min(c.Errors, c.Calls-c.Empty))
	return c
}

// usageEntry is how one capability's counts are written in a report.
func usageEntry(name string, c usageCount) string {
	return name + ":" + strconv.Itoa(c.Calls) + ":" + strconv.Itoa(c.Empty) + ":" + strconv.Itoa(c.Errors)
}

// chunks splits one snapshot into report bodies that each fit the receiver's
// whole-request limit. A capability is never split, so each report's entries
// are whole and the receiver can key them by (install id, day, nonce, name).
// It reports false when any report, even one holding a single entry, would be
// over the limit: such a day can never be sent.
func (r *usageRecorder) chunks(snap usageSnapshot) ([][]byte, bool) {
	names := make([]string, 0, len(snap.Counts))
	for name, c := range snap.Counts {
		if clampUsage(c).Calls > 0 {
			names = append(names, name)
		}
	}
	sort.Strings(names)

	body := func(usage string) []byte {
		out, _ := json.Marshal(usageReportBody{
			Project: projectID, Event: "usage", Version: r.cfg.Version, Runtime: r.cfg.Runtime,
			InstallID: snap.InstallID, UsageDay: snap.Day, UsageNonce: snap.Nonce, Usage: usage,
		})
		return out
	}
	var out [][]byte
	current := ""
	for _, name := range names {
		entry := usageEntry(name, clampUsage(snap.Counts[name]))
		if len(body(entry)) > usageMaxRequest {
			return nil, false
		}
		if current != "" && len(body(current+","+entry)) > usageMaxRequest {
			out = append(out, body(current))
			current = ""
		}
		if current == "" {
			current = entry
		} else {
			current += "," + entry
		}
	}
	if current != "" {
		out = append(out, body(current))
	}
	return out, true
}

// usageLockWait is the most a send waits for the send lock. SendUsage runs
// right after the heartbeat in a CLI process about to exit, so it must not hold
// that process; a send that cannot get the lock is skipped and retried later.
const usageLockWait = 250 * time.Millisecond

// reserveSlot takes the right to send, once for every usageMinInterval across
// all processes, and returns the time it was taken. Under the send lock it
// reads the clock, then the last attempt, then records this one before
// anything is uploaded. The slot is held when the last attempt is less than
// usageMinInterval away in either direction (a clock moved back a little
// waits until it passes the stamp); a missing, unparsable or invalid stamp, or
// one further away, frees it. A stamp that cannot be read for a transient
// reason, a lock that cannot be had, or a cancel defers the send.
func (r *usageRecorder) reserveSlot(ctx context.Context, root *os.Root) (time.Time, bool) {
	lockCtx, cancel := context.WithTimeout(ctx, usageLockWait)
	defer cancel()
	unlock, err := lockIn(lockCtx, root, usageLockFile)
	if err != nil {
		return time.Time{}, false
	}
	defer unlock()
	now := r.cfg.Now().UTC()
	data, err := readChecked(root, usageLastSendFile, maxStateFile)
	switch {
	case err == nil:
		if last, perr := time.Parse(time.RFC3339, strings.TrimSpace(string(data))); perr == nil {
			if gap := now.Sub(last); gap > -usageMinInterval && gap < usageMinInterval {
				return time.Time{}, false
			}
		}
	case errors.Is(err, fs.ErrNotExist), errors.Is(err, errInvalid):
		// no usable stamp: the slot is free
	default:
		return time.Time{}, false
	}
	if ctx.Err() != nil {
		return time.Time{}, false
	}
	if writeAtomic(root, usageLastSendFile, []byte(now.Format(time.RFC3339))) != nil {
		return time.Time{}, false
	}
	syncDir(root)
	return now, true
}

// Send uploads completed days to url and returns when done, when the post
// budget is spent, or on the first failure, which it returns. A nil client
// means a default one with the heartbeat's timeout.
//
// A snapshot is claimed by renaming it to a name only this sender holds, so a
// second sender cannot send it too. It is deleted once every report of it got
// a 2xx, and also when its day is past the 14-day retention, when the receiver
// rejects it as usage_invalid, or when it is invalid on disk (see sendClaim).
// Any other failure leaves the claim for a later run to take over.
func (r *usageRecorder) Send(ctx context.Context, url string, client *http.Client) error {
	if r.cfg.Enabled == nil || !r.cfg.Enabled() {
		return nil
	}
	id := r.cfg.InstallID()
	if id == "" {
		return nil
	}
	// One Send at a time in this process: the heartbeat's run and the daily
	// tick may both call it.
	r.sendMu.Lock()
	defer r.sendMu.Unlock()
	if ctx.Err() != nil {
		return nil
	}
	root := openUsageRoot(r.cfg.Dir)
	if root == nil {
		return nil // not a private directory of ours: usage is skipped
	}
	defer func() { _ = root.Close() }()
	var now time.Time
	if r.testNoIntervalGuard {
		now = r.cfg.Now().UTC()
	} else {
		var ok bool
		if now, ok = r.reserveSlot(ctx, root); !ok {
			return nil
		}
	}
	client = noRedirect(client)
	// One directory sync when the send ends makes its deletions durable.
	defer syncDir(root)
	d, err := root.Open(".")
	if err != nil {
		return nil
	}
	entries, err := d.ReadDir(-1)
	_ = d.Close()
	if err != nil {
		return nil
	}

	today := now.Format(dayLayout)
	oldest := now.AddDate(0, 0, -int(usageRetention/(24*time.Hour))).Format(dayLayout)
	var names []string
	for _, e := range entries {
		if e.Type().IsRegular() { // a link, a pipe or a directory is never ours
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)
	sweepTemps(root, names, now)

	posts := 0
	for _, name := range names {
		// Expiry is decided from the name alone, before any read, so a file
		// that cannot be read still expires.
		day, ok := usageFileDay(name)
		if !ok {
			continue // not a usage file: leave it alone
		}
		if day < oldest {
			_ = root.Remove(name)
			continue
		}
		if day >= today {
			continue // the day is not over
		}
		claim, ok := r.claim(root, name, now)
		if !ok {
			continue
		}
		done, err := r.sendClaim(ctx, root, claim, id, url, client, &posts)
		if err != nil {
			return err
		}
		if !done {
			return nil // the post budget is spent; the claim waits for the next run
		}
	}
	return nil
}

// usageFileDay returns the day in a snapshot or claim name.
func usageFileDay(name string) (string, bool) {
	if m := usageSnapshotPattern.FindStringSubmatch(name); m != nil {
		return m[1], true
	}
	if m := usageClaimPattern.FindStringSubmatch(name); m != nil {
		return m[1], true
	}
	return "", false
}

// claim takes a snapshot, or a claim idle for usageClaimStale, by renaming it
// to a fresh claim name that carries the time it was taken, so the time is
// there the instant the claim is. It returns the claim's name in root, and
// false when another sender got there first or the claim is still active.
func (r *usageRecorder) claim(root *os.Root, name string, now time.Time) (string, bool) {
	base := name
	if m := usageClaimPattern.FindStringSubmatch(name); m != nil {
		taken, err := strconv.ParseInt(m[3], 10, 64)
		if err != nil {
			return "", false
		}
		// Active means taken less than usageClaimStale ago. A claim taken "in the
		// future" comes from a clock corrected backwards since: it is treated as
		// abandoned. Taking a claim over is a rename of its current name, which
		// only one sender can win. A clock correction can still let a takeover
		// overlap posts the first sender is making; those duplicate entries are
		// what the receiver's query-time dedupe (install id, day, nonce,
		// capability) exists for.
		if age := now.Sub(time.Unix(taken, 0)); age >= 0 && age < usageClaimStale {
			return "", false
		}
		base = m[1] + "-" + m[2] + ".json"
	}
	suffix, err := randomHex(8)
	if err != nil {
		return "", false
	}
	if r.testHookBeforeClaim != nil {
		r.testHookBeforeClaim()
	}
	claim := base + ".upload-" + strconv.FormatInt(now.Unix(), 10) + "-" + suffix
	if err := root.Rename(name, claim); err != nil {
		return "", false
	}
	syncDir(root)
	if r.testHookAfterClaim != nil {
		r.testHookAfterClaim(filepath.Join(r.cfg.Dir, claim))
	}
	return claim, true
}

// usageMaxFile is the most a snapshot may hold: 74 capabilities at the largest
// encoding is a few kilobytes, so anything beyond this cannot be ours.
const usageMaxFile = 64 << 10

// usageNameShape is the shape of a capability name.
var usageNameShape = regexp.MustCompile(`^[a-z][a-z0-9_]{0,39}$`)

// validSnapshot reports whether a snapshot's contents are what its file name
// says and only names this process could have counted: the day and nonce must
// be the claim name's, and every capability must be well-formed and on the
// approved list.
func (r *usageRecorder) validSnapshot(snap usageSnapshot, id, day, nonce string) bool {
	if snap.InstallID != id || snap.Day != day || snap.Nonce != nonce {
		return false
	}
	for name := range snap.Counts {
		if !usageNameShape.MatchString(name) || !r.cfg.Capabilities[name] {
			return false
		}
	}
	return true
}

// sendClaim posts every report of a claimed snapshot. It returns done false
// when the post budget ran out before the file was finished. A claim is
// deleted when every report got a 2xx, when the receiver rejects it as
// usage_invalid, or when it is invalid on disk: not a private regular file of
// ours (errInvalid), unparsable, counted under another install id,
// inconsistent with its name, or too big for any request. A claim that could
// not be read for a transient reason stays for a later run.
func (r *usageRecorder) sendClaim(ctx context.Context, root *os.Root, claim, id, url string, client *http.Client, posts *int) (bool, error) {
	m := usageClaimPattern.FindStringSubmatch(claim)
	if m == nil {
		return true, nil
	}
	data, err := readChecked(root, claim, usageMaxFile)
	switch {
	case errors.Is(err, errInvalid):
		_ = root.Remove(claim)
		return true, nil
	case err != nil:
		return true, nil // transient (or already gone): the claim waits
	}
	var snap usageSnapshot
	if err := json.Unmarshal(data, &snap); err != nil || !r.validSnapshot(snap, id, m[1], m[2]) {
		_ = root.Remove(claim)
		return true, nil
	}
	bodies, ok := r.chunks(snap)
	if !ok {
		_ = root.Remove(claim)
		return true, nil
	}
	for _, body := range bodies {
		if *posts >= usageMaxPosts {
			return false, nil
		}
		*posts++
		status, answer, err := postUsage(ctx, client, url, body)
		switch {
		case err != nil:
			return true, err
		case status >= 200 && status < 300:
		case status == http.StatusUnprocessableEntity && answer == usageInvalidBody:
			_ = root.Remove(claim) // the receiver will never accept this day
			return true, nil
		default:
			return true, &usageStatusError{status: status}
		}
	}
	_ = root.Remove(claim)
	return true, nil
}

// usageStatusError is a non-2xx answer that is not a final rejection.
type usageStatusError struct{ status int }

func (e *usageStatusError) Error() string {
	return "telemetry: usage report answered HTTP " + strconv.Itoa(e.status)
}

// noRedirect returns a copy of the client that never follows a redirect: a
// report is a POST to one address, and a redirect must neither resend it
// elsewhere nor turn into a GET whose answer reads as an acknowledgement. A nil
// client means a default one with the heartbeat's timeout.
func noRedirect(c *http.Client) *http.Client {
	if c == nil {
		c = &http.Client{Timeout: 3 * time.Second}
	}
	clone := *c
	clone.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return &clone
}

// postUsage posts one report and returns the status and, for a 422, the whole
// body. A body that cannot be read completely is an error, so a rejection cut
// short in transit is never taken for the exact rejection code.
func postUsage(ctx context.Context, client *http.Client, url string, body []byte) (int, string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return 0, "", err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return 0, "", err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusUnprocessableEntity {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64))
		return resp.StatusCode, "", nil
	}
	// One byte over the code's length is enough to tell an exact body from a longer one.
	answer, err := io.ReadAll(io.LimitReader(resp.Body, int64(len(usageInvalidBody))+1))
	if err != nil {
		return resp.StatusCode, "", err
	}
	return resp.StatusCode, string(answer), nil
}
