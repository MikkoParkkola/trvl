package main

import (
	"flag"
	"fmt"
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

const llmsPath = "../../llms-full.txt"

// llms.txt (hand-written: install, setup, trust boundaries) points agents to the
// generated reference.
func TestLLMSTxtPointsToTheGeneratedReference(t *testing.T) {
	b, err := os.ReadFile("../../llms.txt")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(normalizeNewlines(string(b)), "llms-full.txt") {
		t.Error("llms.txt does not point to llms-full.txt, the generated command and field reference")
	}
}

func normalizeNewlines(s string) string { return strings.ReplaceAll(s, "\r\n", "\n") }

func TestLLMSTxtVersionSkipsUnreleased(t *testing.T) {
	log := "# Changelog\n\n## [Unreleased]\n\n- x\n\n## [1.33.0-rc.1] - 2027-01-02\n\n## [1.32.0] - 2026-12-07\n"
	got, err := newestReleaseIn(log)
	if err != nil || got != "1.33.0-rc.1" {
		t.Fatalf("got %q, %v; want the newest numbered heading 1.33.0-rc.1", got, err)
	}
	got, err = newestReleaseIn(strings.ReplaceAll(log, "\n", "\r\n"))
	if err != nil || got != "1.33.0-rc.1" {
		t.Fatalf("CRLF changelog: got %q, %v", got, err)
	}
	if _, err := newestReleaseIn("# Changelog\n\n## [Unreleased]\n"); err == nil {
		t.Fatal("a changelog with no numbered release must be an error, not an empty version")
	}
}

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
		t.Fatalf("llms-full.txt is missing: run `go test ./cmd/trvl -run LLMSTxt -update` and commit it (%v)", err)
	}
	if normalizeNewlines(string(got)) != want {
		t.Fatalf("llms-full.txt is stale: run `go test ./cmd/trvl -run LLMSTxt -update` and commit the result\nfirst difference: %s", firstDifference(normalizeNewlines(string(got)), want))
	}
}

// firstDifference names the first line where two texts differ.
func firstDifference(have, want string) string {
	h, w := strings.Split(have, "\n"), strings.Split(want, "\n")
	for i := 0; i < len(h) && i < len(w); i++ {
		if h[i] != w[i] {
			return fmt.Sprintf("line %d: checked in %q, rendered %q", i+1, h[i], w[i])
		}
	}
	return fmt.Sprintf("lengths differ: checked in %d lines, rendered %d", len(h), len(w))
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
