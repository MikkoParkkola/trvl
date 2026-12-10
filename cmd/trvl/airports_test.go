package main

import (
	"strings"
	"testing"
)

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
