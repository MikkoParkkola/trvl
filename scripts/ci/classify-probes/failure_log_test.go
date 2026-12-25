package main

import "testing"

// Text from a provider can neither start a runner command nor carry a
// terminal escape into the job log.
func TestFailureLogDefusesCommandsAndControls(t *testing.T) {
	got := failureLog("### one\n::error::fake\n\x1b[31mred ##[add-mask]x\n")
	if want := "| ### one\n| ::error::fake\n| \\x1b[31mred # #[add-mask]x"; got != want {
		t.Errorf("failureLog = %q, want %q", got, want)
	}
}
