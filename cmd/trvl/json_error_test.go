package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"testing"

	"github.com/spf13/cobra"
)

// MIK-11042: a command run with --format json that fails must leave one JSON
// object with the error on stdout, not nothing.
func TestReportFailureAsJSON(t *testing.T) {
	newCmd := func(format string) *cobra.Command {
		c := &cobra.Command{Use: "weekend"}
		c.Flags().String("format", "table", "")
		_ = c.Flags().Set("format", format)
		return c
	}
	boom := errors.New("explore request: google refused further requests")

	var out bytes.Buffer
	reportFailureAsJSON(newCmd("json"), boom, &out)
	var got map[string]any
	if err := json.Unmarshal(out.Bytes(), &got); err != nil {
		t.Fatalf("stdout is not JSON: %q", out.String())
	}
	if got["success"] != false || got["error"] != boom.Error() {
		t.Errorf("got %v", got)
	}

	out.Reset()
	reportFailureAsJSON(newCmd("table"), boom, &out)
	if out.Len() != 0 {
		t.Errorf("table format must not print JSON, got %q", out.String())
	}

	out.Reset()
	reportFailureAsJSON(&cobra.Command{Use: "noformat"}, boom, &out)
	if out.Len() != 0 {
		t.Errorf("command without a format flag must not print JSON, got %q", out.String())
	}
}
