package ground

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/MikkoParkkola/trvl/internal/models"
)

// Refusal pause: after a 429, a 403 or a tool error naming a limit, no call
// goes out for baolauPause, or for a longer Retry-After up to baolauPauseCap
// (so a hostile header cannot silence the provider for good). In-process only.
const (
	baolauPause    = 15 * time.Minute
	baolauPauseCap = time.Hour
)

var (
	// baolauSlot keeps one call in flight, so a refusal is known before the
	// next call starts. A channel, not a mutex, so a queued search can cancel.
	baolauSlot = make(chan struct{}, 1)

	baolauPauseMu    sync.Mutex
	baolauPauseUntil time.Time
)

func baolauResetPause() {
	baolauPauseMu.Lock()
	baolauPauseUntil = time.Time{}
	baolauPauseMu.Unlock()
}

func baolauPaused(now time.Time) bool {
	baolauPauseMu.Lock()
	defer baolauPauseMu.Unlock()
	return now.Before(baolauPauseUntil)
}

func baolauStartPause(now time.Time, retryAfter string) {
	d := baolauPause
	if ra := baolauRetryAfter(retryAfter, now); ra > d {
		d = min(ra, baolauPauseCap)
	}
	baolauPauseMu.Lock()
	baolauPauseUntil = now.Add(d)
	baolauPauseMu.Unlock()
}

// baolauRetryAfter decodes delta-seconds or an HTTP date; 0 when absent or bad.
func baolauRetryAfter(v string, now time.Time) time.Duration {
	v = strings.TrimSpace(v)
	if s, err := strconv.Atoi(v); err == nil && s > 0 {
		return time.Duration(min(s, int(baolauPauseCap/time.Second))) * time.Second
	}
	if t, err := http.ParseTime(v); err == nil {
		return t.Sub(now)
	}
	return 0
}

// baolauText strips control characters from provider text and cuts it at 256
// bytes on a rune boundary.
func baolauText(s string) string {
	s = strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, s))
	if len(s) <= 256 {
		return s
	}
	cut := 256
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut]
}

func baolauRefusalText(msg string) bool {
	m := strings.ToLower(msg)
	return strings.Contains(m, "limit") || strings.Contains(m, "quota") || strings.Contains(m, "too many")
}

type baolauRPCAnswer struct {
	Result struct {
		IsError           bool            `json:"isError"`
		StructuredContent json.RawMessage `json:"structuredContent"`
		Content           []struct {
			Text string `json:"text"`
		} `json:"content"`
	} `json:"result"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error"`
}

// SearchBaolau asks Baolau's search_routes for one leg. The gate runs first;
// opts.Type becomes mode only for train, bus or ferry. No retry, no paging.
func SearchBaolau(ctx context.Context, from, to, date string, opts SearchOptions) ([]models.GroundRoute, error) {
	if _, err := models.ParseDate(date); err != nil {
		return nil, fmt.Errorf("baolau: invalid date %q: %w", date, err)
	}
	origin, destination, err := baolauGate(ctx, from, to)
	if err != nil {
		return nil, err
	}
	if baolauPaused(baolauNow()) {
		return nil, fmt.Errorf("baolau: paused after a refusal: %w", models.ErrRateLimited)
	}
	select {
	case baolauSlot <- struct{}{}:
		defer func() { <-baolauSlot }()
	case <-ctx.Done():
		return nil, fmt.Errorf("baolau: waiting for the previous call: %w", ctx.Err())
	}
	if baolauPaused(baolauNow()) {
		return nil, fmt.Errorf("baolau: paused after a refusal: %w", models.ErrRateLimited)
	}
	if err := baolauLimiter.Wait(ctx); err != nil {
		return nil, fmt.Errorf("baolau: rate limiter: %w", err)
	}
	args := map[string]any{"origin": origin, "destination": destination, "date": date, "currency": opts.Currency}
	switch opts.Type {
	case "train", "bus", "ferry":
		args["mode"] = opts.Type
	}
	answer, err := baolauCall(ctx, args)
	if err != nil {
		return nil, err
	}
	routes := baolauBuild(answer, baolauNow())
	return routes, baolauNotice(answer, len(routes))
}

// baolauCall sends the one tools/call this source ever makes.
func baolauCall(ctx context.Context, args map[string]any) (*baolauAnswer, error) {
	body, err := json.Marshal(map[string]any{
		"jsonrpc": "2.0", "id": 1, "method": "tools/call",
		"params": map[string]any{"name": "search_routes", "arguments": args},
	})
	if err != nil {
		return nil, fmt.Errorf("baolau: marshal request: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, baolauMCPURL, bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("baolau: build request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	resp, err := baolauClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("baolau: request: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	switch {
	case resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode == http.StatusForbidden:
		baolauStartPause(baolauNow(), resp.Header.Get("Retry-After"))
		return nil, fmt.Errorf("baolau: HTTP %d: %w", resp.StatusCode, models.ErrRateLimited)
	case resp.StatusCode != http.StatusOK:
		return nil, fmt.Errorf("baolau: HTTP %d", resp.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, fmt.Errorf("baolau: read answer: %w", err)
	}
	var rpc baolauRPCAnswer
	if err := json.Unmarshal(raw, &rpc); err != nil {
		return nil, fmt.Errorf("baolau: decode answer: %w", err)
	}
	msg := ""
	if rpc.Error != nil {
		msg = rpc.Error.Message
	} else if rpc.Result.IsError {
		msg = "tool error"
		if len(rpc.Result.Content) > 0 {
			msg = rpc.Result.Content[0].Text
		}
	}
	if rpc.Error != nil || rpc.Result.IsError {
		msg = baolauText(msg)
		if baolauRefusalText(msg) {
			baolauStartPause(baolauNow(), "")
			return nil, fmt.Errorf("baolau: refused: %s: %w", msg, models.ErrRateLimited)
		}
		return nil, fmt.Errorf("baolau: %s", msg)
	}
	var a baolauAnswer
	if len(rpc.Result.StructuredContent) == 0 {
		return nil, errors.New("baolau: answer without structuredContent")
	}
	if err := json.Unmarshal(rpc.Result.StructuredContent, &a); err != nil {
		return nil, fmt.Errorf("baolau: decode departures: %w", err)
	}
	return &a, nil
}
