package main

import (
	"os"
	"strings"
	"testing"
)

// MIK-11661: the trip commands take the time an assistant's tool call has, not
// one of their own, so the same question gets the same answer in both places.
func TestTripCommandsShareTheToolCallsTime(t *testing.T) {
	for _, file := range []string{"route.go", "trip.go", "tripcost.go", "weekend.go", "multicity.go", "when.go", "nested.go"} {
		src, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(src), "context.WithTimeout(cmd.Context(), searchctx.CommandLimit)") {
			t.Errorf("%s sets a time limit of its own", file)
		}
	}
}
