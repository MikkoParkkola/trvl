package main

import (
	"strings"
	"testing"
)

func TestAirportsCmd_NoMatchExitsNonZero(t *testing.T) {
	old := format
	t.Cleanup(func() { format = old })
	for _, f := range []string{"table", "json"} {
		format = f
		if err := executeCommandExpectError(t, airportsCmd(), "Atlantis"); err == nil {
			t.Errorf("format %s: no match must return an error (non-zero exit)", f)
		}
	}
}

func TestAirportsCmd_MissSuggestsSimilarCities(t *testing.T) {
	old := format
	t.Cleanup(func() { format = old })
	format = "table"
	err := executeCommandExpectError(t, airportsCmd(), "Berlim")
	if err == nil || !strings.Contains(err.Error(), "did you mean: berlin") {
		t.Errorf("error = %v, want a berlin suggestion", err)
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
