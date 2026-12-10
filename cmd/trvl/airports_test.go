package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestAirportsCmd_MissExitsZeroWithReasonOnStderr(t *testing.T) {
	old := format
	t.Cleanup(func() { format = old })
	for _, f := range []string{"table", "json"} {
		format = f
		var errOut bytes.Buffer
		cmd := airportsCmd()
		cmd.SetErr(&errOut)
		cmd.SilenceUsage, cmd.SilenceErrors = true, true
		cmd.SetArgs([]string{"Berlim"})
		var runErr error
		out := captureStdout(t, func() { runErr = cmd.Execute() })
		if runErr != nil {
			t.Errorf("format %s: a miss must exit 0, got %v", f, runErr)
		}
		if !strings.Contains(errOut.String(), "Did you mean: berlin") {
			t.Errorf("format %s: stderr = %q, want a berlin suggestion", f, errOut.String())
		}
		if f == "json" && (!strings.Contains(out, `"success": false`) || !strings.Contains(out, `"airports": []`)) {
			t.Errorf("json miss stdout = %s, want success false and an empty list", out)
		}
		if f == "table" && out != "" {
			t.Errorf("table miss wrote to stdout: %q", out)
		}
	}
}

func TestAirportsCmd_TableAndJSON(t *testing.T) {
	old := format
	t.Cleanup(func() { format = old })

	format = "table"
	out := executeCommandWithStdout(t, airportsCmd(), "Berlin")
	if !strings.Contains(out, "BER") || !strings.Contains(out, "52.36") {
		t.Errorf("table output lacks BER with coordinates:\n%s", out)
	}

	format = "json"
	out = executeCommandWithStdout(t, airportsCmd(), "ber")
	for _, want := range []string{`"code": "BER"`, `"latitude": 52.36`, `"success": true`} {
		if !strings.Contains(out, want) {
			t.Errorf("json output lacks %s:\n%s", want, out)
		}
	}
}
