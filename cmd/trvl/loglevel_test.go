package main

import (
	"context"
	"log/slog"
	"testing"
)

func TestCLILogLevelDefaultsToErrors(t *testing.T) {
	cases := []struct {
		verbose bool
		env     string
		want    slog.Level
	}{
		{false, "", slog.LevelError},
		{false, "bogus", slog.LevelError},
		{false, "warn", slog.LevelWarn},
		{false, " INFO ", slog.LevelInfo},
		{false, "debug", slog.LevelDebug},
		{true, "", slog.LevelDebug},
		{true, "error", slog.LevelDebug},
	}
	for _, c := range cases {
		if got := cliLogLevel(c.verbose, c.env); got != c.want {
			t.Errorf("cliLogLevel(%v, %q) = %v, want %v", c.verbose, c.env, got, c.want)
		}
	}
}

func TestRootHasVerboseFlag(t *testing.T) {
	f := rootCmd.PersistentFlags().Lookup("verbose")
	if f == nil || f.Shorthand != "v" {
		t.Fatalf("root command needs a persistent --verbose/-v flag, got %+v", f)
	}
}

func TestRootCommandQuietsWarningsByDefault(t *testing.T) {
	t.Setenv("TRVL_LOG_LEVEL", "")
	defer slog.SetLogLoggerLevel(slog.LevelInfo)
	slog.SetLogLoggerLevel(slog.LevelInfo)
	rootCmd.SetArgs([]string{"visa", "--passport", "JP", "--destination", "IE"})
	defer rootCmd.SetArgs(nil)
	savedFormat := format
	defer func() { format = savedFormat }()
	if err := rootCmd.Execute(); err != nil {
		t.Fatal(err)
	}
	if slog.Default().Enabled(context.Background(), slog.LevelWarn) {
		t.Fatal("after a CLI command runs, WARN must be below the default level")
	}
}

func TestMCPCommandKeepsItsLogLevel(t *testing.T) {
	if !keepsOwnLogLevel(mcpCmd()) {
		t.Fatal("the mcp server must not have its log level lowered by the CLI default")
	}
	if keepsOwnLogLevel(hotelsCmd()) {
		t.Fatal("search commands must use the quiet CLI default")
	}
}
