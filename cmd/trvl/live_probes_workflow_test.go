package main

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

// pinnedAction is an action reference pinned to a full commit.
var pinnedAction = regexp.MustCompile(`^actions/upload-artifact@[0-9a-f]{40}$`)

// MIK-11474: the nightly live-probe run keeps a timeline of its tests and of the
// refusal markers it saw (with the test Go attached each to, when it did) as an artifact,
// so the first Google refusal of any night can be read afterwards. The upload is the
// LAST step and can neither skip nor fail the steps before it: an upload problem must
// never hide a probe alert or a probe-blind count.
func TestLiveProbesWorkflowKeepsTheTraceAsAnArtifact(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "..", ".github", "workflows", "live-probes.yml"))
	if err != nil {
		t.Fatal(err)
	}
	var wf struct {
		Jobs map[string]struct {
			Steps []struct {
				Name            string         `yaml:"name"`
				If              string         `yaml:"if"`
				Uses            string         `yaml:"uses"`
				With            map[string]any `yaml:"with"`
				ContinueOnError any            `yaml:"continue-on-error"`
			} `yaml:"steps"`
		} `yaml:"jobs"`
	}
	if err := yaml.Unmarshal(data, &wf); err != nil {
		t.Fatal(err)
	}
	job, ok := wf.Jobs["live-probes"]
	if !ok || len(job.Steps) == 0 {
		t.Fatal("the workflow has no live-probes job with steps")
	}
	last := job.Steps[len(job.Steps)-1]
	if !strings.HasPrefix(last.Uses, "actions/upload-artifact@") {
		t.Fatalf("the last step is %q (uses %q), want an upload-artifact step", last.Name, last.Uses)
	}
	if !pinnedAction.MatchString(last.Uses) {
		t.Errorf("the action %q is not pinned to a full 40-digit commit", last.Uses)
	}
	if strings.TrimSpace(last.If) != "always()" {
		t.Errorf("the upload step has if %q, want exactly always(): a night that failed is the one to read", last.If)
	}
	if last.ContinueOnError != true {
		t.Errorf("continue-on-error = %v, want true: an upload problem must not fail the job", last.ContinueOnError)
	}
	if got, _ := last.With["name"].(string); !strings.Contains(got, "${{ github.run_attempt }}") {
		t.Errorf("name = %v, want it to carry the evaluated run attempt so a rerun can upload its own trace", last.With["name"])
	}
	if got := last.With["path"]; got != "probe-trace.jsonl" {
		t.Errorf("path = %v, want probe-trace.jsonl (the allowlisted trace, never probes.json)", got)
	}
	if got := last.With["retention-days"]; got != 14 {
		t.Errorf("retention-days = %v, want 14", got)
	}
}
