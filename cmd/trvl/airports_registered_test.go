package main

import "testing"

// TestAirportsCommand_Registered runs the command through the root command,
// as a user does.
func TestAirportsCommand_Registered(t *testing.T) {
	cmd, _, err := rootCmd.Find([]string{"airports", "Berlin"})
	if err != nil || cmd == nil || cmd.Name() != "airports" {
		t.Fatalf("rootCmd.Find(airports Berlin) = %v, %v; want the airports command", cmd, err)
	}
}
