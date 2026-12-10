package telemetry

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestUsageURLIsTheHeartbeatEndpointOverrideIncluded(t *testing.T) {
	t.Setenv("TRVL_TELEMETRY_ENDPOINT", "")
	if got := usageURL(); got != defaultEndpoint {
		t.Fatalf("usageURL() = %q, want the default %q", got, defaultEndpoint)
	}
	t.Setenv("TRVL_TELEMETRY_ENDPOINT", "http://collector.example/v1/heartbeat")
	if got := usageURL(); got != "http://collector.example/v1/heartbeat" {
		t.Fatalf("usageURL() = %q, want the override", got)
	}
}

func TestUsageTickSendsAtStartThenOnEveryTickAndStopsWithItsContext(t *testing.T) {
	ticks := make(chan time.Time)
	var sends atomic.Int32
	sent := make(chan struct{}, 8)
	ctx, cancel := context.WithCancel(context.Background())
	finished := make(chan struct{})
	go func() {
		defer close(finished)
		runUsageTick(ctx, ticks, func() {
			sends.Add(1)
			sent <- struct{}{}
		})
	}()
	wait := func(want int32) {
		t.Helper()
		select {
		case <-sent:
		case <-time.After(5 * time.Second):
			t.Fatalf("send %d never happened", want)
		}
		if got := sends.Load(); got != want {
			t.Fatalf("sends = %d, want %d", got, want)
		}
	}
	wait(1) // at start
	ticks <- time.Now()
	wait(2)
	ticks <- time.Now()
	wait(3)
	cancel()
	select {
	case <-finished:
	case <-time.After(5 * time.Second):
		t.Fatal("the tick loop did not stop when its context ended")
	}
	if got := sends.Load(); got != 3 {
		t.Fatalf("sends = %d after cancel, want 3", got)
	}
}

// TestUsageRetentionStaysInsideTheReceiversWindow ties the client's retention
// to the shared corpus: the receiver must accept every day the client may
// still send, with a day to spare.
func TestUsageRetentionStaysInsideTheReceiversWindow(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "..", "workers", "heartbeat", "contract.json"))
	if err != nil {
		t.Fatalf("read corpus: %v", err)
	}
	var rows []struct {
		Body   string `json:"body"`
		Status int    `json:"status"`
	}
	if err := json.Unmarshal(data, &rows); err != nil {
		t.Fatalf("parse corpus: %v", err)
	}
	accepted, rejected := false, false
	for _, row := range rows {
		if !strings.Contains(row.Body, `"event":"usage"`) {
			continue
		}
		if strings.Contains(row.Body, `{{today-15}}`) && row.Status == 204 {
			accepted = true
		}
		if strings.Contains(row.Body, `{{today-16}}`) && row.Status == 422 {
			rejected = true
		}
	}
	if !accepted || !rejected {
		t.Fatal("the corpus must pin 15 days accepted and 16 days rejected for a usage report")
	}
	const receiverWindowDays = 15 // the oldest accepted corpus row
	retentionDays := int(usageRetention / (24 * time.Hour))
	if retentionDays+1 > receiverWindowDays {
		t.Fatalf("client keeps reports %d days; the receiver accepts %d, which leaves less than a day to spare",
			retentionDays, receiverWindowDays)
	}
}
