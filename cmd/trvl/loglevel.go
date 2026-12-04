package main

import (
	"log/slog"
	"os"
	"strings"

	"github.com/spf13/cobra"
)

var verboseFlag bool

// cliLogLevel picks the slog level for CLI commands. Provider warnings
// (blocked, rate-limited, cookie-store misses) are already summarised in each
// command's provider-status output, so by default only errors reach stderr.
// --verbose shows everything; TRVL_LOG_LEVEL names a level explicitly and wins
// over the default but not over --verbose.
func cliLogLevel(verbose bool, env string) slog.Level {
	if verbose {
		return slog.LevelDebug
	}
	switch strings.ToLower(strings.TrimSpace(env)) {
	case "debug":
		return slog.LevelDebug
	case "info":
		return slog.LevelInfo
	case "warn", "warning":
		return slog.LevelWarn
	}
	return slog.LevelError
}

// keepsOwnLogLevel reports whether cmd runs the MCP server, which keeps the
// standard level: its stdio transport already discards log output, and its
// HTTP transport's logs are an operator's only trace.
func keepsOwnLogLevel(cmd *cobra.Command) bool {
	for c := cmd; c != nil; c = c.Parent() {
		if c.Name() == "mcp" {
			return true
		}
	}
	return false
}

// applyCLILogLevel sets the default slog level before a command runs.
func applyCLILogLevel(cmd *cobra.Command) {
	if keepsOwnLogLevel(cmd) {
		return
	}
	slog.SetLogLoggerLevel(cliLogLevel(verboseFlag, os.Getenv("TRVL_LOG_LEVEL")))
}
