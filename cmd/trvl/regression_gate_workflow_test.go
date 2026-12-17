package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

// MIK-11426: the structure of the regression-test-gate workflow, read with a real
// YAML parser. GitHub counts a SKIPPED required job as satisfied, so every trigger
// must reach ONE job whose effective check name is require-test-for-fix and which can
// never be skipped: no job-level if, no needs.
func TestRegressionGateWorkflowStructure(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "..", ".github", "workflows", "regression-test-gate.yml"))
	if err != nil {
		t.Fatal(err)
	}
	var wf struct {
		On          map[string]any `yaml:"on"`
		Permissions map[string]string
		Jobs        map[string]struct {
			Name        string            `yaml:"name"`
			If          *string           `yaml:"if"`
			Needs       any               `yaml:"needs"`
			Permissions map[string]string `yaml:"permissions"`
			Steps       []struct {
				Name            string            `yaml:"name"`
				If              string            `yaml:"if"`
				Run             string            `yaml:"run"`
				Env             map[string]string `yaml:"env"`
				ContinueOnError any               `yaml:"continue-on-error"`
			} `yaml:"steps"`
		}
	}
	if err := yaml.Unmarshal(data, &wf); err != nil {
		t.Fatal(err)
	}

	for _, trigger := range []string{"pull_request", "merge_group", "workflow_dispatch"} {
		if _, ok := wf.On[trigger]; !ok {
			t.Errorf("the workflow has no %s trigger", trigger)
		}
	}
	if len(wf.Jobs) != 1 {
		t.Fatalf("every trigger must reach ONE job, the workflow has %d", len(wf.Jobs))
	}
	job, ok := wf.Jobs["require-test-for-fix"]
	if !ok {
		t.Fatal("the only job is not keyed require-test-for-fix")
	}
	if job.Name != "" && job.Name != "require-test-for-fix" {
		t.Errorf("the job's name %q changes the check name away from require-test-for-fix", job.Name)
	}
	if job.If != nil {
		t.Errorf("the job has a job-level if (%q): it could be skipped, and a skipped required job counts as satisfied", *job.If)
	}
	if job.Needs != nil {
		t.Errorf("the job has needs (%v): a skipped dependency would skip it", job.Needs)
	}

	for scope, perms := range map[string]map[string]string{"workflow": wf.Permissions, "job": job.Permissions} {
		for name, level := range perms {
			if level == "write" {
				t.Errorf("the %s requests write access to %s", scope, name)
			}
		}
	}
	if wf.Permissions["contents"] != "read" || wf.Permissions["pull-requests"] != "read" {
		t.Errorf("workflow permissions must be contents: read and pull-requests: read, got %v", wf.Permissions)
	}

	// Two guarded steps do the work, in this order: "Eligibility and checkout" (a
	// dispatched run only) runs scripts/ci/gate-dispatch.sh; "Regression rule" (every
	// event but merge_group) runs scripts/ci/regression-gate.sh. The dispatcher reads
	// the rule step's conclusion by this exact name, so the name is part of the
	// contract. Neither step may swallow a failure.
	elig, rule := -1, -1
	for i, s := range job.Steps {
		if s.ContinueOnError != nil {
			t.Errorf("step %q has continue-on-error: a failure there would not fail the check", s.Name)
		}
		switch s.Name {
		case "Eligibility and checkout":
			if elig != -1 {
				t.Error("two steps are named Eligibility and checkout")
			}
			elig = i
			if s.If != "github.event_name == 'workflow_dispatch'" {
				t.Errorf("the eligibility step must be guarded by exactly the dispatch event, got %q", s.If)
			}
			if !strings.Contains(s.Run, "scripts/ci/gate-dispatch.sh") {
				t.Errorf("the eligibility step must run scripts/ci/gate-dispatch.sh, got %q", s.Run)
			}
		case "Regression rule":
			if rule != -1 {
				t.Error("two steps are named Regression rule")
			}
			rule = i
			if s.If != "github.event_name != 'merge_group'" {
				t.Errorf("the rule step must run for every event but merge_group, got %q", s.If)
			}
			if !strings.Contains(s.Run, "scripts/ci/regression-gate.sh") {
				t.Errorf("the rule step must run scripts/ci/regression-gate.sh, got %q", s.Run)
			}
			// The label names go in as a JSON array, never a comma-joined string.
			if !strings.Contains(s.Env["PR_LABELS"], "toJSON(github.event.pull_request.labels.*.name)") {
				t.Errorf("the rule step must pass PR_LABELS as toJSON(label names), got %q", s.Env["PR_LABELS"])
			}
		}
	}
	if elig == -1 || rule == -1 {
		t.Fatalf("the steps Eligibility and checkout (%d) and Regression rule (%d) must both exist", elig, rule)
	}
	if elig > rule {
		t.Error("eligibility must run before the rule")
	}
}
