package main

import (
	"testing"
)

// MIK-11332: cobra adds its own help and completion commands to the root the
// first time any test executes it, so a test that counts rootCmd.Commands()
// depends on test order. productCommands lists only what trvl registers.
func TestProductCommandsIgnoreCobraDefaults(t *testing.T) {
	own := map[string]bool{}
	for _, c := range rootCmd.Commands() {
		own[c.Name()] = true
	}
	before := len(productCommands(rootCmd))

	// What Execute does on first use.
	rootCmd.InitDefaultHelpCmd()
	rootCmd.InitDefaultCompletionCmd()
	t.Cleanup(func() {
		for _, c := range rootCmd.Commands() {
			if !own[c.Name()] {
				rootCmd.RemoveCommand(c)
			}
		}
	})

	// Either cobra's defaults were added by an earlier test or just now; the
	// listing must come out the same.
	if after := len(productCommands(rootCmd)); after != before {
		t.Errorf("productCommands changed from %d to %d after cobra added its defaults", before, after)
	}
	for _, c := range productCommands(rootCmd) {
		if c.Name() == "help" || c.Name() == "completion" {
			t.Errorf("productCommands lists cobra's own %q command", c.Name())
		}
	}
}
