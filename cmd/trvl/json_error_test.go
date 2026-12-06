package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"testing"

	"github.com/spf13/cobra"
)

// TestExecuteReportingJSON drives the real ExecuteC path with a persistent
// --format flag on the root and a command-local one on a subcommand.
func TestExecuteReportingJSON(t *testing.T) {
	newRoot := func() *cobra.Command {
		root := &cobra.Command{Use: "trvl", SilenceUsage: true, SilenceErrors: true}
		var pf string
		root.PersistentFlags().StringVar(&pf, "format", "table", "")
		fail := func(*cobra.Command, []string) error { return errors.New("upstream refused") }
		root.AddCommand(&cobra.Command{Use: "inherits", RunE: fail})
		local := &cobra.Command{Use: "local", RunE: fail}
		var lf string
		local.Flags().StringVar(&lf, "format", "table", "")
		root.AddCommand(local)
		root.AddCommand(&cobra.Command{Use: "ok", RunE: func(*cobra.Command, []string) error { return nil }})
		return root
	}
	cases := []struct {
		args     []string
		wantOK   bool
		wantJSON bool
	}{
		{[]string{"inherits", "--format", "json"}, false, true},
		{[]string{"local", "--format", "json"}, false, true},
		{[]string{"inherits"}, false, false},
		{[]string{"ok", "--format", "json"}, true, false},
	}
	for _, tc := range cases {
		root := newRoot()
		root.SetArgs(tc.args)
		var out bytes.Buffer
		ok := executeReportingJSON(root, &out)
		if ok != tc.wantOK {
			t.Errorf("%v: ok = %v, want %v", tc.args, ok, tc.wantOK)
		}
		var got map[string]any
		isJSON := json.Unmarshal(out.Bytes(), &got) == nil && got["error"] == "upstream refused"
		if isJSON != tc.wantJSON {
			t.Errorf("%v: stdout %q, want JSON error = %v", tc.args, out.String(), tc.wantJSON)
		}
	}
}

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
