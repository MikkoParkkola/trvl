package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"
)

// The production Worker (workers/heartbeat/wrangler.jsonc) writes to this
// Analytics Engine dataset of this account.
const (
	aeAccount = "e88256e8f368cdae614ec878b7b8f98a"
	aeDataset = "trvl_heartbeat"
	aeURL     = "https://api.cloudflare.com/client/v4/accounts/" + aeAccount + "/analytics_engine/sql"
	// aeRetentionDays is the documented retention of Analytics Engine points
	// (three months); a window that starts older can have lost points.
	aeRetentionDays = 90
)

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
	body, err := io.ReadAll(io.LimitReader(resp.Body, 64<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("the Analytics Engine answered HTTP %d", resp.StatusCode)
	}
	return body, nil
}

// decodeAE reads the two JSONEachRow answers of one window. It refuses sampled
// input (any row with a sample interval other than 1) and an answer that holds
// fewer rows for a day than the count query says.
func decodeAE(rows, counts []byte) ([]Row, error) {
	var out []Row
	perDay := map[string]int{}
	dec := json.NewDecoder(bytes.NewReader(rows))
	for dec.More() {
		var r aeRow
		if err := dec.Decode(&r); err != nil {
			return nil, fmt.Errorf("the rows answer is not JSONEachRow: %w", err)
		}
		if r.Sample != "" {
			if f, err := r.Sample.Float64(); err != nil || f != 1 {
				return nil, fmt.Errorf("the dataset is sampled (interval %s): the readout would not be exact", r.Sample)
			}
		}
		out = append(out, Row{Install: r.Install, Day: r.Day, Nonce: r.Nonce, Usage: r.Usage})
		perDay[r.Day]++
	}
	dec = json.NewDecoder(bytes.NewReader(counts))
	for dec.More() {
		var c aeCount
		if err := dec.Decode(&c); err != nil {
			return nil, fmt.Errorf("the count answer is not JSONEachRow: %w", err)
		}
		if n, err := c.N.Int64(); err != nil || int64(perDay[c.Day]) != n {
			return nil, fmt.Errorf("day %s: %d rows read, the dataset counts %s: the answer is partial", c.Day, perDay[c.Day], c.N)
		}
	}
	return out, nil
}

// readAnalyticsEngine reads the usage points of a window, SELECT only.
func readAnalyticsEngine(ctx context.Context, token, start, end string) ([]Row, error) {
	where := fmt.Sprintf("FROM %s WHERE blob2 = 'usage' AND blob7 = 'usage-layout-1' AND blob4 >= '%s' AND blob4 <= '%s'", aeDataset, start, end)
	rows, err := aeQuery(ctx, token, "SELECT blob3 AS install, blob4 AS day, blob5 AS nonce, blob6 AS usage, _sample_interval AS si "+where+" FORMAT JSONEachRow")
	if err != nil {
		return nil, err
	}
	counts, err := aeQuery(ctx, token, "SELECT blob4 AS day, count() AS n "+where+" GROUP BY day FORMAT JSONEachRow")
	if err != nil {
		return nil, err
	}
	return decodeAE(rows, counts)
}
