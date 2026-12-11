package main

import "testing"

// startTelemetry must configure usage with the build version: an unconfigured
// recorder records and sends nothing, so without this call the binary never
// counts a tool call. (The real heartbeat it then starts is a no-op in a test
// binary.)
func TestStartTelemetryConfiguresUsage(t *testing.T) {
	orig := configureUsage
	t.Cleanup(func() { configureUsage = orig })

	calls := 0
	configureUsage = func(version string) {
		calls++
		if version != Version {
			t.Errorf("ConfigureUsage(%q), want (%q)", version, Version)
		}
	}

	startTelemetry()

	if calls != 1 {
		t.Fatalf("ConfigureUsage called %d times, want 1", calls)
	}
}
