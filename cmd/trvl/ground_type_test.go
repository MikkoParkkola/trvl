package main

import (
	"strings"
	"testing"

	"github.com/spf13/cobra"
)

func TestGroundTypeFollowsTheNameAndTheFlag(t *testing.T) {
	for line, want := range map[string]string{
		"ground A B 2027-07-01":              "",
		"ground A B 2027-07-01 --type ferry": "ferry",
		"train A B 2027-07-01":               "train",
		"bus A B 2027-07-01":                 "bus",
		"train A B 2027-07-01 --type bus":    "bus",
	} {
		got := "not run"
		cmd := groundCmd()
		cmd.RunE = func(cmd *cobra.Command, _ []string) error {
			got = groundType(cmd, cmd.Flag("type").Value.String())
			return nil
		}
		root := &cobra.Command{Use: "trvl"}
		root.AddCommand(cmd)
		root.SetArgs(strings.Fields(line))
		if err := root.Execute(); err != nil {
			t.Fatalf("%s: %v", line, err)
		}
		if got != want {
			t.Errorf("trvl %s: type %q, want %q", line, got, want)
		}
	}
}

func TestInstallHelpNamesEveryClientAndNoBrokenForm(t *testing.T) {
	help := mcpInstallCmd().Long
	if strings.Contains(help, "--list") {
		t.Error("the help names --list, which the command does not have")
	}
	for _, client := range []string{"claude-desktop", "cursor", "claude-code", "windsurf", "codex", "vscode", "gemini", "amazon-q", "zed", "lm-studio"} {
		if !strings.Contains(strings.ToLower(help), strings.ReplaceAll(client, "claude-desktop", "claude desktop")) {
			t.Errorf("the help does not name the client %s", client)
		}
	}
}
