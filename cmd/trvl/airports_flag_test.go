package main

import (
	"strings"
	"testing"

	"github.com/spf13/cobra"
)

// TestAirportsCmd_InheritedFormatFlag runs the command under a root that
// carries the persistent --format flag (as the real root does), on a match and
// on a miss. A fresh root keeps the global rootCmd's command count untouched.
func TestAirportsCmd_InheritedFormatFlag(t *testing.T) {
	old := format
	t.Cleanup(func() { format = old })

	run := func(args ...string) (string, error) {
		root := &cobra.Command{Use: "trvl", SilenceUsage: true, SilenceErrors: true}
		root.PersistentFlags().StringVar(&format, "format", "table", "output format")
		root.AddCommand(airportsCmd())
		root.SetArgs(args)
		var err error
		out := captureStdout(t, func() { err = root.Execute() })
		return out, err
	}

	out, err := run("airports", "Berlin", "--format", "json")
	if err != nil || !strings.Contains(out, `"code": "BER"`) {
		t.Errorf("match: err %v, output:\n%s", err, out)
	}
	out, err = run("airports", "Atlantis", "--format", "json")
	if err != nil || !strings.Contains(out, `"success": false`) || !strings.Contains(out, `"airports": []`) {
		t.Errorf("miss: err %v, output:\n%s", err, out)
	}
}
