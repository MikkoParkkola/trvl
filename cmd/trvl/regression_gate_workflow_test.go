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
				Name string            `yaml:"name"`
				If   string            `yaml:"if"`
				Run  string            `yaml:"run"`
				Env  map[string]string `yaml:"env"`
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

	// The dispatch path runs ONE script for eligibility, checkout and the rule; the
	// pull_request path runs the rule script directly.
	dispatchScript, ruleScript := 0, 0
	for _, s := range job.Steps {
		if strings.Contains(s.If, "workflow_dispatch") && strings.Contains(s.Run, "scripts/ci/gate-dispatch.sh") {
			dispatchScript++
		}
		if strings.Contains(s.Run, "scripts/ci/regression-gate.sh") && !strings.Contains(s.If, "workflow_dispatch") {
			ruleScript++
			// The label names go in as a JSON array, never a comma-joined string.
			if !strings.Contains(s.Env["PR_LABELS"], "toJSON(github.event.pull_request.labels.*.name)") {
				t.Errorf("the pull_request path must pass PR_LABELS as toJSON(labels names), got %q", s.Env["PR_LABELS"])
			}
		}
	}
	if dispatchScript != 1 {
		t.Errorf("want exactly one workflow_dispatch step that runs scripts/ci/gate-dispatch.sh, got %d", dispatchScript)
	}
	if ruleScript != 1 {
		t.Errorf("want exactly one non-dispatch step that runs scripts/ci/regression-gate.sh, got %d", ruleScript)
	}
}
