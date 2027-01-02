package main

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/models"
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
		if f == "json" {
			var got models.AirportLookupResult
			if err := json.Unmarshal([]byte(out), &got); err != nil {
				t.Fatalf("json miss stdout is not one JSON document: %v\n%s", err, out)
			}
			if got.Success || got.Count != 0 || got.Airports == nil || len(got.Airports) != 0 || got.Query != "Berlim" {
				t.Errorf("json miss = %+v, want success false, count 0, an empty (non-null) list, query Berlim", got)
			}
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
	out = executeCommandWithStdout(t, airportsCmd(), "NYC")
	for _, want := range []string{"JFK", "EWR", "LGA"} {
		if !strings.Contains(out, want) {
			t.Errorf("airports of the city code NYC lack %s:\n%s", want, out)
		}
	}

	format = "json"
	out = executeCommandWithStdout(t, airportsCmd(), "ber")
	for _, want := range []string{`"code": "BER"`, `"latitude": 52.36`, `"success": true`} {
		if !strings.Contains(out, want) {
			t.Errorf("json output lacks %s:\n%s", want, out)
		}
	}
}

func TestFlightsCmd_SharedCityNameOffersItsAirports(t *testing.T) {
	cmd := flightsCmd()
	cmd.SetArgs([]string{"HEL", "Springfield", "2030-02-10"})
	cmd.SilenceUsage, cmd.SilenceErrors = true, true
	err := cmd.Execute()
	if err == nil || !strings.Contains(err.Error(), "SGF (") || !strings.Contains(err.Error(), "SPI (") {
		t.Errorf("err = %v, want both Springfield airports", err)
	}
}
