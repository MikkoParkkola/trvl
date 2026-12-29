// Package main is the entrypoint for the trvl CLI.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"time"

	"github.com/spf13/cobra"

	"github.com/MikkoParkkola/trvl/internal/selfupdate"
	"github.com/MikkoParkkola/trvl/internal/telemetry"
)

func main() {
	// Fire-and-forget daily update check. Returns immediately; the
	// goroutine writes a one-line stderr notice on the NEXT invocation
	// once the cache is warm. Skipped automatically for dev builds and
	// CI environments. Bounded to 6 s so trvl's actual exit isn't
	// noticeably delayed even if GitHub is slow.
	ctx, cancel := context.WithCancel(context.Background())
	selfupdate.CheckInBackground(ctx, Version, os.Stderr)
	defer cancel()

	startTelemetry()

	helpFirstUse(rootCmd, time.Now())
	if !executeReportingJSON(rootCmd, os.Stdout) {
		os.Exit(1)
	}
}

// configureUsage is telemetry.ConfigureUsage; a test replaces it to see the call.
var configureUsage = telemetry.ConfigureUsage

// startTelemetry configures usage counting and starts the daily heartbeat.
// Usage is configured first, because the heartbeat's run also uploads finished
// days of usage counts.
func startTelemetry() {
	// Usage counts: an MCP server tallies tool calls and uploads finished days
	// with the heartbeat's daily run (see telemetry.ConfigureUsage). The names
	// it may count are the approved list in internal/telemetry.
	configureUsage(Version)

	// Anonymous heartbeat (at most once / 24h) to
	// https://telemetry.revaluator.ai/v1/heartbeat.
	// TRVL_TELEMETRY_ENDPOINT replaces that URL. Uses a non-cancellable
	// context so a fast exit doesn't abort it mid-send; the 3s client timeout
	// bounds it. Opt out with TRVL_NO_TELEMETRY / NO_TELEMETRY / DO_NOT_TRACK;
	// auto-skipped for CI and dev builds. See telemetry.HeartbeatInBackground
	// (MIK-6568).
	telemetry.HeartbeatInBackground(context.Background(), Version)
}

// executeReportingJSON runs the CLI and reports whether it succeeded; a
// failure in --format json mode also leaves a JSON error object on w.
func executeReportingJSON(root *cobra.Command, w io.Writer) bool {
	cmd, err := root.ExecuteC()
	if err == nil {
		return true
	}
	reportFailureAsJSON(cmd, err, w)
	return false
}

// reportFailureAsJSON gives a failed command run with --format json a JSON
// error object on stdout, so scripts and agents parsing stdout get the reason
// (cobra already prints it to stderr). Commands with their own --format flag
// are covered because the flag is read from the command that ran.
func reportFailureAsJSON(cmd *cobra.Command, err error, w io.Writer) {
	if f, ferr := cmd.Flags().GetString("format"); ferr != nil || f != "json" {
		return
	}
	// A command that printed its own JSON before failing has said it all.
	var own ownJSONError
	if errors.As(err, &own) {
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"success": false, "error": err.Error()})
}
