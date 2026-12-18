package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

// MIK-11474: the nightly live-probe run keeps its per-test trace as an artifact, so
// the call that drew the first Google refusal can be read from any night. The upload
// is the LAST step and can neither skip nor fail the steps before it: an upload
// problem must never hide a probe alert or a probe-blind count.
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
	if !strings.Contains(last.Uses, "@") || len(strings.SplitN(last.Uses, "@", 2)[1]) < 40 {
		t.Errorf("the action %q is not pinned to a commit", last.Uses)
	}
	if !strings.Contains(last.If, "always()") {
		t.Errorf("the upload step has if %q, want always(): a night that failed is the one to read", last.If)
	}
	if last.ContinueOnError != true {
		t.Errorf("continue-on-error = %v, want true: an upload problem must not fail the job", last.ContinueOnError)
	}
	if got := last.With["path"]; got != "probe-trace.jsonl" {
		t.Errorf("path = %v, want probe-trace.jsonl (the allowlisted trace, never probes.json)", got)
	}
	if got := last.With["retention-days"]; got != 14 {
		t.Errorf("retention-days = %v, want 14", got)
	}
}
