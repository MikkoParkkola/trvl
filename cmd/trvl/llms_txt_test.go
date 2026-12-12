package main

import (
	"flag"
	"os"
	"strings"
	"testing"
)

// llms.txt is the machine-readable map of trvl for agents. It is generated, never
// edited: this test renders it from the real command tree and the model types'
// JSON tags and fails when the checked-in file differs. Regenerate with
//
//	go test ./cmd/trvl -run LLMSTxt -update
//
// (MIK-11191).
var updateLLMS = flag.Bool("update", false, "rewrite llms.txt from the command tree")

const llmsPath = "../../llms.txt"

func normalizeNewlines(s string) string { return strings.ReplaceAll(s, "\r\n", "\n") }

func TestLLMSTxtIsCurrent(t *testing.T) {
	want, err := renderLLMSTxt()
	if err != nil {
		t.Fatalf("render llms.txt: %v", err)
	}
	if *updateLLMS {
		if err := os.WriteFile(llmsPath, []byte(want), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	got, err := os.ReadFile(llmsPath)
	if err != nil {
		t.Fatalf("llms.txt is missing: run `go test ./cmd/trvl -run LLMSTxt -update` and commit it (%v)", err)
	}
	if normalizeNewlines(string(got)) != want {
		t.Fatal("llms.txt is stale: run `go test ./cmd/trvl -run LLMSTxt -update` and commit the result")
	}
}

func TestLLMSTxtCoversTheSurface(t *testing.T) {
	out, err := renderLLMSTxt()
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"# trvl",
		"Generated for trvl ",
		"CHANGELOG.md",
		// commands and flags, from cobra
		"### trvl flights", "--provider", "--provider-timeout", "### trvl hotels", "--unverified",
		"### trvl mcp", "--read-token",
		// JSON fields, from the model tags
		"provider_statuses", "completeness", "price_provenance", "price_basis", "monthly_billing",
		// examples shared with docs/integrating.md
		"## Examples", "HotelSearchResult",
		// the does-not-exist list
		"## Names that do not exist",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("llms.txt does not contain %q", want)
		}
	}
	if strings.Contains(out, "\r") {
		t.Error("llms.txt contains a carriage return; it must be byte-identical on every OS")
	}
}

// Every command section states its own status, so a chunk read alone is not
// mistaken for a current command.
func TestLLMSTxtEveryCommandStatesItsStatus(t *testing.T) {
	out, err := renderLLMSTxt()
	if err != nil {
		t.Fatal(err)
	}
	for _, sec := range strings.Split(out, "\n### trvl")[1:] {
		head, _, _ := strings.Cut(sec, "\n")
		if !strings.Contains(sec, "Status: ") {
			t.Errorf("command section %q has no Status line", strings.TrimSpace(head))
		}
	}
}

// The does-not-exist table cannot rot: every invented name must be absent from
// the tree and every real replacement present.
func TestLLMSTxtDoesNotExistTableIsTrue(t *testing.T) {
	if len(notExistNames) == 0 {
		t.Fatal("the does-not-exist table is empty")
	}
	for _, n := range notExistNames {
		if llmsNameExists(n.Invented) {
			t.Errorf("%q is listed as not existing but it exists", n.Invented)
		}
		if !llmsNameExists(n.Real) {
			t.Errorf("%q is listed as the real name for %q but it does not exist", n.Real, n.Invented)
		}
	}
}
