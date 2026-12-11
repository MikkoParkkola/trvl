package models

import (
	"bytes"
	"encoding/json"
	"os"
	"regexp"
	"strings"
	"testing"
)

// docs/integrating.md is the contract page for downstream integrators. Every
// JSON example in it is decoded into the real model type named on its fence
// line (```json HotelSearchResult), unknown fields refused, so the page cannot
// drift away from what trvl prints (MIK-11191).
const integratingDoc = "../../docs/integrating.md"

var fenceRE = regexp.MustCompile("(?s)```json ([A-Za-z]+)\n(.*?)```")

func readIntegratingDoc(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile(integratingDoc)
	if err != nil {
		t.Fatalf("integrator contract page is missing: %v", err)
	}
	// A Windows checkout may turn the page's line endings into CRLF.
	return strings.ReplaceAll(string(b), "\r\n", "\n")
}

func TestIntegratingDocCoversTheContract(t *testing.T) {
	doc := readIntegratingDoc(t)
	for _, want := range []string{
		"provider_statuses", "completeness", "checked_no_hit", "timeout", "rate_limited",
		"price_basis", "price_confidence", "price_provenance", "live", "estimated", "unavailable",
		"monthly", "month", "--read-token", "TRVL_MCP_READ_TOKEN",
		"TRVL_NO_TELEMETRY", "DO_NOT_TRACK", "TRVL_DISABLE_UPDATE_CHECK",
		"never claim", "no results", `"state": "complete"`,
	} {
		if !strings.Contains(doc, want) {
			t.Errorf("integrator page does not mention %q", want)
		}
	}
}

func TestIntegratingDocExamplesDecodeIntoTheRealModels(t *testing.T) {
	doc := readIntegratingDoc(t)
	blocks := fenceRE.FindAllStringSubmatch(doc, -1)
	if len(blocks) < 4 {
		t.Fatalf("found %d typed json examples, want at least 4 (statuses and completeness, price basis and confidence, provenance, monthly rental)", len(blocks))
	}
	targets := map[string]func() any{
		"HotelSearchResult":  func() any { return new(HotelSearchResult) },
		"FlightSearchResult": func() any { return new(FlightSearchResult) },
		"GroundSearchResult": func() any { return new(GroundSearchResult) },
	}
	seen := map[string]bool{}
	for _, b := range blocks {
		name, body := b[1], b[2]
		mk, ok := targets[name]
		if !ok {
			t.Errorf("example type %q is not a known model", name)
			continue
		}
		dec := json.NewDecoder(bytes.NewReader([]byte(body)))
		dec.DisallowUnknownFields()
		if err := dec.Decode(mk()); err != nil {
			t.Errorf("%s example does not decode into the model: %v\n%s", name, err, body)
		}
		seen[name] = true
	}
	for _, name := range []string{"HotelSearchResult", "FlightSearchResult", "GroundSearchResult"} {
		if !seen[name] {
			t.Errorf("no %s example in the integrator page", name)
		}
	}
}
