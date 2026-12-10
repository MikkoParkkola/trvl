package telemetry

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/MikkoParkkola/trvl/internal/atomicjson"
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
func (r *usageRecorder) chunks(snap usageSnapshot) [][]byte {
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
	return out
}

// intervalElapsed reports whether usageMinInterval has passed since the last
// send attempt. A last attempt in the future, from a clock that moved back,
// does not hold a send back.
func (r *usageRecorder) intervalElapsed(now time.Time) bool {
	data, err := os.ReadFile(filepath.Join(r.cfg.Dir, usageLastSendFile))
	if err != nil {
		return true
	}
	last, err := time.Parse(time.RFC3339, strings.TrimSpace(string(data)))
	if err != nil {
		return true
	}
	gap := now.Sub(last)
	return gap < 0 || gap >= usageMinInterval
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
	if !r.testNoIntervalGuard {
		if !r.intervalElapsed(now) {
			return nil
		}
		_ = atomicjson.WriteBytes(filepath.Join(r.cfg.Dir, usageLastSendFile), []byte(now.Format(time.RFC3339)))
	}
	if client == nil {
		client = &http.Client{Timeout: 3 * time.Second}
	}
	entries, err := os.ReadDir(r.cfg.Dir)
	if err != nil {
		return nil
	}

	today := now.Format(usageDayLayout)
	oldest := now.AddDate(0, 0, -int(usageRetention/(24*time.Hour))).Format(usageDayLayout)
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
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
// to a fresh claim name. It reports false when another sender got there first
// or when the claim is still active.
func (r *usageRecorder) claim(path, name string, now time.Time) (string, bool) {
	base := name
	if m := usageClaimPattern.FindStringSubmatch(name); m != nil {
		info, err := os.Stat(path)
		if err != nil || now.Sub(info.ModTime()) < usageClaimStale {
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
	claim := filepath.Join(r.cfg.Dir, base+".upload-"+suffix)
	if err := os.Rename(path, claim); err != nil {
		return "", false
	}
	// The claim's clock starts now, so only a send that has stalled for
	// usageClaimStale can be taken over.
	_ = os.Chtimes(claim, now, now)
	if r.testHookAfterClaim != nil {
		r.testHookAfterClaim(claim)
	}
	return claim, true
}

// sendClaim posts every report of a claimed snapshot. It returns done false
// when the post budget ran out before the file was finished.
func (r *usageRecorder) sendClaim(ctx context.Context, claim, id, url string, client *http.Client, posts *int) (bool, error) {
	data, err := os.ReadFile(claim)
	if err != nil {
		return true, nil
	}
	var snap usageSnapshot
	if err := json.Unmarshal(data, &snap); err != nil || snap.InstallID != id {
		// Unreadable, or counted under an install id that has since been reset.
		_ = os.Remove(claim)
		return true, nil
	}
	for _, body := range r.chunks(snap) {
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

// postUsage posts one report and returns the status and the start of the body.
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
	answer, _ := io.ReadAll(io.LimitReader(resp.Body, 64))
	return resp.StatusCode, string(answer), nil
}
