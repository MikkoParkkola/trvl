package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
	"time"
)

// The production Worker (MikkoParkkola/telemetry, worker/wrangler.jsonc)
// writes to this
// Analytics Engine dataset of this account.
const (
	aeAccount = "e88256e8f368cdae614ec878b7b8f98a"
	aeDataset = "trvl_heartbeat"
	aeURL     = "https://api.cloudflare.com/client/v4/accounts/" + aeAccount + "/analytics_engine/sql"
	// aeRetentionDays is the documented retention of Analytics Engine points
	// (three months); a window that starts older can have lost points.
	aeRetentionDays = 90
	// aeMaxBody bounds one answer; a larger one is refused, never cut.
	aeMaxBody = 64 << 20
	// samplingSlackDays widens the sampling check before the window.
	//
	// Why the check covers only write days from the window's first day minus
	// this slack up to today, not the whole retention: Analytics Engine
	// samples when points are written, per index (each install has its own),
	// keeping "an equal amount of data ... for each index within a specific
	// time frame" and marking every kept row with its _sample_interval
	// (Cloudflare's sampling page, read 2026-12-24). A dropped point therefore
	// leaves kept points with an interval above 1 from about its own write
	// time; a sampled point written long before the window says nothing about
	// it. The window's usage rows are written from its first day minus one
	// on (the Worker accepts a usage day up to one day after its write).
	//
	// What is not known: the page gives no length for that "time frame", so
	// three days of slack beyond the one needed cover it being up to about
	// three days; and the page does not promise that a dropped point leaves
	// any trace ("There is no guarantee you can retrieve any one individual
	// record"), so the readout says its counts may understate usage by an
	// unknown amount.
	// Query-time sampling (a long or complex query may read sampled data) is
	// caught where it matters by decodeAE, which refuses any counted usage row
	// whose interval is not 1.
	samplingSlackDays = 4
)

// samplingSpanStart is the first UTC write day the sampling check covers for
// a window starting on start (YYYY-MM-DD, already validated by run).
func samplingSpanStart(start string) string {
	d, _ := time.Parse(time.DateOnly, start)
	return d.AddDate(0, 0, -samplingSlackDays).Format(time.DateOnly)
}

// samplingSpanSQL is the write-time condition of the sampling queries: from
// the span's first day on, up to now.
func samplingSpanSQL(start string) string {
	return "timestamp >= toDateTime('" + samplingSpanStart(start) + " 00:00:00')"
}

type aeRow struct {
	Install string      `json:"install"`
	Day     string      `json:"day"`
	Nonce   string      `json:"nonce"`
	Usage   string      `json:"usage"`
	Sample  json.Number `json:"si"`
}

type aeCount struct {
	Day string      `json:"day"`
	N   json.Number `json:"n"`
}

func aeQuery(ctx context.Context, token, sql string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, aeURL, bytes.NewBufferString(sql))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	client := &http.Client{Timeout: 60 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(resp.Body, aeMaxBody+1))
	if err != nil {
		return nil, err
	}
	if len(body) > aeMaxBody {
		return nil, fmt.Errorf("the Analytics Engine answer is larger than %d bytes: not read", aeMaxBody)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("the Analytics Engine answered HTTP %d", resp.StatusCode)
	}
	return body, nil
}

// decodeAE reads the two JSONEachRow answers of one window. Every row must
// carry an explicit sample interval of exactly 1, and the per-day row counts
// must equal the counts the dataset reports: each day in either answer once in
// both, with the same number. Anything else is refused as partial or sampled.
func decodeAE(rows, counts []byte) ([]Row, error) {
	var out []Row
	perDay := map[string]int{}
	// Sampled rows by usage day and interval, so a refusal names them all.
	sampled := map[[2]string]int{}
	dec := json.NewDecoder(bytes.NewReader(rows))
	for dec.More() {
		var r aeRow
		if err := dec.Decode(&r); err != nil {
			return nil, fmt.Errorf("the rows answer is not JSONEachRow: %w", err)
		}
		f, err := r.Sample.Float64()
		if r.Sample == "" || err != nil {
			return nil, fmt.Errorf("a row has sample interval %q instead of 1: the readout would not be exact", r.Sample)
		}
		if f != 1 {
			sampled[[2]string{r.Day, r.Sample.String()}]++
			continue
		}
		out = append(out, Row{Install: r.Install, Day: r.Day, Nonce: r.Nonce, Usage: r.Usage})
		perDay[r.Day]++
	}
	if len(sampled) > 0 {
		lines := make([]string, 0, len(sampled))
		for k, n := range sampled {
			lines = append(lines, fmt.Sprintf("  usage day %s, interval %s: %d row(s) observed", k[0], k[1], n))
		}
		sort.Strings(lines)
		return nil, fmt.Errorf("the window holds usage rows with a sample interval above 1: the readout would not be exact\n%s", strings.Join(lines, "\n"))
	}
	counted := map[string]bool{}
	dec = json.NewDecoder(bytes.NewReader(counts))
	for dec.More() {
		var c aeCount
		if err := dec.Decode(&c); err != nil {
			return nil, fmt.Errorf("the count answer is not JSONEachRow: %w", err)
		}
		if counted[c.Day] {
			return nil, fmt.Errorf("day %s is counted twice in the count answer", c.Day)
		}
		counted[c.Day] = true
		if n, err := c.N.Int64(); err != nil || int64(perDay[c.Day]) != n {
			return nil, fmt.Errorf("day %s: %d rows read, the dataset counts %s: the answer is partial", c.Day, perDay[c.Day], c.N)
		}
	}
	for day := range perDay {
		if !counted[day] {
			return nil, fmt.Errorf("day %s has rows but no count: the answer cannot be checked", day)
		}
	}
	return out, nil
}

// decodeMaxSample reads the `SELECT max(_sample_interval)` answer over the
// sampling span. It covers heartbeats too, so a sampled install whose usage
// rows were dropped is still seen. An empty or missing answer is refused.
func decodeMaxSample(body []byte) error {
	var m struct {
		Max json.Number `json:"m"`
	}
	dec := json.NewDecoder(bytes.NewReader(body))
	if !dec.More() || dec.Decode(&m) != nil || m.Max == "" {
		return errors.New("the sampling check returned no answer: the readout would not be exact")
	}
	if f, err := m.Max.Float64(); err != nil || f != 1 {
		return fmt.Errorf("the dataset holds sampled points (interval %s): the readout would not be exact", m.Max)
	}
	return nil
}

// aeSend sends one query; tests replace it to answer from saved bodies.
var aeSend = aeQuery

// sampledDetail adds to a refusal of the sampling gate which UTC write days,
// kinds and intervals are sampled, counts only. It only explains: the gate has
// already refused, and the refusal stands whatever this query answers. The
// kind is a fixed label, because a heartbeat's event name is client text.
func sampledDetail(ctx context.Context, token, start string, gate error) error {
	body, err := aeSend(ctx, token, "SELECT toDate(timestamp) AS day, blob2 AS kind, blob7 AS layout, _sample_interval AS si, count() AS n FROM "+aeDataset+
		" WHERE _sample_interval > 1 AND "+samplingSpanSQL(start)+" GROUP BY day, kind, layout, si FORMAT JSONEachRow")
	var lines []string
	if err == nil {
		lines, err = decodeSampledDays(body)
	}
	if err != nil || len(lines) == 0 {
		return fmt.Errorf("%w (the sampled days could not be read)", gate)
	}
	return fmt.Errorf("%w\n%s", gate, strings.Join(lines, "\n"))
}

// decodeSampledDays turns the grouped answer into one line per UTC write day,
// kind (usage or heartbeat) and interval, sorted.
func decodeSampledDays(body []byte) ([]string, error) {
	type key struct{ day, kind, si string }
	counts := map[key]int64{}
	dec := json.NewDecoder(bytes.NewReader(body))
	for dec.More() {
		var r struct {
			Day    string      `json:"day"`
			Kind   string      `json:"kind"`
			Layout string      `json:"layout"`
			SI     json.Number `json:"si"`
			N      json.Number `json:"n"`
		}
		if err := dec.Decode(&r); err != nil {
			return nil, err
		}
		n, err := r.N.Int64()
		if err != nil {
			return nil, err
		}
		// The same two blobs the usage read selects on name a usage point.
		kind := "heartbeat"
		if r.Kind == "usage" && r.Layout == "usage-layout-1" {
			kind = "usage"
		}
		counts[key{r.Day, kind, r.SI.String()}] += n
	}
	lines := make([]string, 0, len(counts))
	for k, n := range counts {
		lines = append(lines, fmt.Sprintf("  %s (UTC write day) %s, interval %s: %d point(s) observed", k.day, k.kind, k.si, n))
	}
	sort.Strings(lines)
	return lines, nil
}

// readAnalyticsEngine reads the usage points of a window, SELECT only.
func readAnalyticsEngine(ctx context.Context, token, start, end string) ([]Row, error) {
	sample, err := aeSend(ctx, token, "SELECT max(_sample_interval) AS m FROM "+aeDataset+" WHERE "+samplingSpanSQL(start)+" FORMAT JSONEachRow")
	if err != nil {
		return nil, err
	}
	if err := decodeMaxSample(sample); err != nil {
		return nil, sampledDetail(ctx, token, start, err)
	}
	where := fmt.Sprintf("FROM %s WHERE blob2 = 'usage' AND blob7 = 'usage-layout-1' AND blob4 >= '%s' AND blob4 <= '%s'", aeDataset, start, end)
	rows, err := aeSend(ctx, token, "SELECT blob3 AS install, blob4 AS day, blob5 AS nonce, blob6 AS usage, _sample_interval AS si "+where+" FORMAT JSONEachRow")
	if err != nil {
		return nil, err
	}
	counts, err := aeSend(ctx, token, "SELECT blob4 AS day, count() AS n "+where+" GROUP BY day FORMAT JSONEachRow")
	if err != nil {
		return nil, err
	}
	return decodeAE(rows, counts)
}
