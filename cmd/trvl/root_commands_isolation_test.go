package main

import (
	"strings"
	"testing"
)

// MIK-11332: cobra adds its own help and completion commands to the root the
// first time any test executes it, so a test that counts rootCmd.Commands()
// depends on test order. productCommands lists only what trvl registers.
func TestProductCommandsIgnoreCobraDefaults(t *testing.T) {
	before := len(productCommands(rootCmd))

	// What Execute does on first use. The defaults stay on the shared root, as
	// they do after any test that runs it: cobra keeps internal state that
	// RemoveCommand does not reset.
	rootCmd.InitDefaultHelpCmd()
	rootCmd.InitDefaultCompletionCmd()

	// The case is only exercised if the defaults are really there.
	names := map[string]bool{}
	for _, c := range rootCmd.Commands() {
		names[c.Name()] = true
	}
	if !names["help"] || !names["completion"] {
		t.Fatalf("cobra's help and completion commands are not on the root: %v", names)
	}
	if after := len(productCommands(rootCmd)); after != before {
		t.Errorf("productCommands changed from %d to %d after cobra added its defaults", before, after)
	}
	for _, c := range productCommands(rootCmd) {
		if c.Name() == "help" || c.Name() == "completion" {
			t.Errorf("productCommands lists cobra's own %q command", c.Name())
		}
	}
}

// productCommands leaves out any command named help or completion, so trvl must
// not register one of its own under either name. A command with those names has
// to be cobra's default, which says so in its Short text.
func TestTrvlRegistersNoCommandNamedLikeACobraDefault(t *testing.T) {
	rootCmd.InitDefaultHelpCmd()
	rootCmd.InitDefaultCompletionCmd()
	for _, c := range rootCmd.Commands() {
		switch c.Name() {
		case "help":
			if !strings.HasPrefix(c.Short, "Help about any command") {
				t.Errorf("a command named help is not cobra's default: %q", c.Short)
			}
		case "completion":
			if !strings.HasPrefix(c.Short, "Generate the autocompletion script") {
				t.Errorf("a command named completion is not cobra's default: %q", c.Short)
			}
		}
	}
}
