package telemetry

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"time"

	"github.com/MikkoParkkola/trvl/internal/atomicjson"
	"github.com/MikkoParkkola/trvl/internal/filelock"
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

// intervalElapsed reports whether usageMinInterval has passed since the last
// send attempt. A last attempt in the future, from a clock that moved back,
// does not hold a send back. It reads the stamp the way the heartbeat reads its
// own: a small regular file, never a link.
func (r *usageRecorder) intervalElapsed(now time.Time) bool {
	stamp, ok := readState(filepath.Join(r.cfg.Dir, usageLastSendFile))
	if !ok {
		return true
	}
	last, err := time.Parse(time.RFC3339, stamp)
	if err != nil {
		return true
	}
	gap := now.Sub(last)
	return gap < 0 || gap >= usageMinInterval
}

// reserveSend takes the right to send, once for every usageMinInterval across
// all processes: under an exclusive lock it checks the last attempt and records
// this one, before anything is uploaded. Where no lock exists it fails closed.
func (r *usageRecorder) reserveSend(ctx context.Context, now time.Time) bool {
	lockCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	unlock, err := filelock.Lock(lockCtx, filepath.Join(r.cfg.Dir, usageLockFile))
	if err != nil {
		return false
	}
	defer unlock()
	if hook := testHookAfterLock; hook != nil {
		hook(filepath.Join(r.cfg.Dir, usageLockFile))
	}
	if !r.intervalElapsed(now) {
		return false
	}
	return atomicjson.WriteBytes(filepath.Join(r.cfg.Dir, usageLastSendFile), []byte(now.Format(time.RFC3339))) == nil
}

// Send uploads completed days to url and returns when done, when the post
// budget is spent, or on the first failure, which it returns. A nil client
// means a default one with the heartbeat's timeout.
//
// A snapshot is claimed by renaming it to a name only this sender holds, so a
// second sender cannot send it too, and it is deleted only after every report
// of it got a 2xx. A failure leaves the claim for a later run to take over.
func (r *usageRecorder) Send(ctx context.Context, url string, client *http.Client) error {
	if r.cfg.Enabled == nil || !r.cfg.Enabled() {
		return nil
	}
	id := r.cfg.InstallID()
	if id == "" {
		return nil
	}
	now := r.cfg.Now().UTC()
	// One Send at a time in this process: the heartbeat's run and the daily
	// tick may both call it.
	r.sendMu.Lock()
	defer r.sendMu.Unlock()
	if !r.testNoIntervalGuard && !r.reserveSend(ctx, now) {
		return nil
	}
	client = noRedirect(client)
	entries, err := os.ReadDir(r.cfg.Dir)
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

	posts := 0
	for _, name := range names {
		day, ok := usageFileDay(name)
		if !ok {
			continue // not a usage file: leave it alone
		}
		path := filepath.Join(r.cfg.Dir, name)
		if day < oldest {
			_ = os.Remove(path)
			continue
		}
		if day >= today {
			continue // the day is not over
		}
		claim, ok := r.claim(path, name, now)
		if !ok {
			continue
		}
		done, err := r.sendClaim(ctx, claim, id, url, client, &posts)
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
// there the instant the claim is. It reports false when another sender got
// there first or when the claim is still active.
func (r *usageRecorder) claim(path, name string, now time.Time) (string, bool) {
	base := name
	if m := usageClaimPattern.FindStringSubmatch(name); m != nil {
		taken, err := strconv.ParseInt(m[3], 10, 64)
		if err != nil || now.Sub(time.Unix(taken, 0)) < usageClaimStale {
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
	claim := filepath.Join(r.cfg.Dir, base+".upload-"+strconv.FormatInt(now.Unix(), 10)+"-"+suffix)
	if err := os.Rename(path, claim); err != nil {
		return "", false
	}
	if r.testHookAfterClaim != nil {
		r.testHookAfterClaim(claim)
	}
	return claim, true
}

// usageMaxFile is the most a snapshot may hold: 74 capabilities at the largest
// encoding is a few kilobytes, so anything beyond this cannot be ours.
const usageMaxFile = 64 << 10

// usageNameShape is the shape of a capability name.
var usageNameShape = regexp.MustCompile(`^[a-z][a-z0-9_]{0,39}$`)

// readUsageFile reads a snapshot the way the heartbeat reads its state files:
// only a regular file (never a link or a pipe), opened as the very file that
// was checked, and read through a cap. The directory is opened as a root, so
// the name cannot reach outside it however it is spelled.
func readUsageFile(dir, name string) ([]byte, bool) {
	if hook := testHookReadState; hook != nil && hook(filepath.Join(dir, name)) != nil {
		return nil, false
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, false
	}
	defer func() { _ = root.Close() }()
	info, err := root.Lstat(name)
	if err != nil || !info.Mode().IsRegular() || info.Size() > usageMaxFile {
		return nil, false
	}
	if hook := testHookAfterLstat; hook != nil {
		hook(filepath.Join(dir, name))
	}
	f, err := root.Open(name)
	if err != nil {
		return nil, false
	}
	defer func() { _ = f.Close() }()
	opened, err := f.Stat()
	if err != nil || !os.SameFile(info, opened) {
		return nil, false
	}
	data, err := io.ReadAll(io.LimitReader(f, usageMaxFile+1))
	if err != nil || len(data) > usageMaxFile {
		return nil, false
	}
	return data, true
}

// validSnapshot reports whether a snapshot's contents are what its file name
// says and only names this process could have counted: the day and nonce must
// be the claim name's, and every capability must be well-formed and, where the
// recorder knows the list, on it.
func (r *usageRecorder) validSnapshot(snap usageSnapshot, id, day, nonce string) bool {
	if snap.InstallID != id || snap.Day != day || snap.Nonce != nonce {
		return false
	}
	// SetUsageCapabilities replaces the list under mu while a send may run.
	r.mu.Lock()
	known := r.cfg.Capabilities
	r.mu.Unlock()
	for name := range snap.Counts {
		if !usageNameShape.MatchString(name) {
			return false
		}
		if len(known) > 1 && !known[name] {
			return false
		}
	}
	return true
}

// sendClaim posts every report of a claimed snapshot. It returns done false
// when the post budget ran out before the file was finished. A file that is
// unreadable, oversized, counted under another install id, inconsistent with its
// name, or that could never fit a request is discarded.
func (r *usageRecorder) sendClaim(ctx context.Context, claim, id, url string, client *http.Client, posts *int) (bool, error) {
	m := usageClaimPattern.FindStringSubmatch(filepath.Base(claim))
	data, ok := readUsageFile(r.cfg.Dir, filepath.Base(claim))
	if !ok || m == nil {
		_ = os.Remove(claim)
		return true, nil
	}
	var snap usageSnapshot
	if err := json.Unmarshal(data, &snap); err != nil || !r.validSnapshot(snap, id, m[1], m[2]) {
		_ = os.Remove(claim)
		return true, nil
	}
	bodies, ok := r.chunks(snap)
	if !ok {
		_ = os.Remove(claim)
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
			_ = os.Remove(claim) // the receiver will never accept this day
			return true, nil
		default:
			return true, &usageStatusError{status: status}
		}
	}
	_ = os.Remove(claim)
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
