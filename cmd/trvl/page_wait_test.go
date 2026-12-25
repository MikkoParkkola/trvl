package main

import (
	"strings"
	"testing"
	"time"
)

// The message gives whole seconds, rounded up, and the reason for the pause.
func TestPrintPageWait(t *testing.T) {
	var out strings.Builder
	printPageWait(&out, 17*time.Second+time.Millisecond)
	if got := out.String(); !strings.HasPrefix(got, "Waiting 18 s before asking Google Flights: another search just ran") || !strings.HasSuffix(got, ".\n") {
		t.Fatalf("message %q", got)
	}
}
