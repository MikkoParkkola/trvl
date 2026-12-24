package main

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

// The capability files in capabilities/ describe trvl's commands to
// mcp-gateway, whose CLI runner (4.0 line, src/capability/executor/
// cli_argv.rs) builds argv from them. These tests hold every file to that
// runner's rules and to trvl's real commands (MIK-11523):
//
//   - every declared input reaches trvl through some argument;
//   - an input that is not required is passed only when given ({arg, if});
//   - before a literal "--" a placeholder may only be the value of a bound
//     option ("--x={p}"), the runner's own rule (element_placeholder); after
//     "--" every element is an operand;
//   - every flag the file passes exists on the command it calls.

// manifestArg is one args item: a plain string, or {arg, if}.
type manifestArg struct {
	Text string // the element template
	If   string // the input whose presence emits it; "" for a plain string
}

func (a *manifestArg) UnmarshalYAML(n *yaml.Node) error {
	if n.Kind == yaml.ScalarNode {
		a.Text = n.Value
		return nil
	}
	var c struct {
		Arg string `yaml:"arg"`
		If  string `yaml:"if"`
	}
	if err := n.Decode(&c); err != nil {
		return err
	}
	a.Text, a.If = c.Arg, c.If
	return nil
}

type manifest struct {
	Name   string `yaml:"name"`
	Schema struct {
		Input struct {
			Properties map[string]struct {
				Type string `yaml:"type"`
			} `yaml:"properties"`
			Required []string `yaml:"required"`
		} `yaml:"input"`
	} `yaml:"schema"`
	Providers struct {
		Primary struct {
			Service string `yaml:"service"`
			Config  struct {
				Command string        `yaml:"command"`
				Args    []manifestArg `yaml:"args"`
			} `yaml:"config"`
		} `yaml:"primary"`
	} `yaml:"providers"`
}

var manifestPlaceholder = regexp.MustCompile(`\{([A-Za-z_][A-Za-z0-9_]*)\}`)

func loadManifests(t *testing.T) map[string]manifest {
	t.Helper()
	files, err := filepath.Glob("../../capabilities/*.yaml")
	if err != nil || len(files) == 0 {
		t.Fatalf("no capability files found (%v)", err)
	}
	out := make(map[string]manifest, len(files))
	for _, f := range files {
		raw, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		var m manifest
		if err := yaml.Unmarshal(raw, &m); err != nil {
			t.Fatalf("%s: %v", f, err)
		}
		out[filepath.Base(f)] = m
	}
	return out
}

func TestCapabilityManifestsFollowTheRunnerRules(t *testing.T) {
	for file, m := range loadManifests(t) {
		cfg := m.Providers.Primary.Config
		if m.Providers.Primary.Service != "cli" || cfg.Command != "trvl" {
			t.Errorf("%s: want service cli running trvl, got %q %q", file, m.Providers.Primary.Service, cfg.Command)
			continue
		}
		required := map[string]bool{}
		for _, r := range m.Schema.Input.Required {
			required[r] = true
		}
		used := map[string]bool{}
		operands := false
		for _, a := range cfg.Args {
			names := manifestPlaceholder.FindAllStringSubmatch(a.Text, -1)
			if len(names) > 1 {
				t.Errorf("%s: %q holds more than one placeholder", file, a.Text)
			}
			if a.If != "" && (len(names) != 1 || names[0][1] != a.If) {
				t.Errorf("%s: %q is passed if %q is given but does not use it", file, a.Text, a.If)
			}
			for _, n := range names {
				p := n[1]
				used[p] = true
				if _, ok := m.Schema.Input.Properties[p]; !ok {
					t.Errorf("%s: %q uses %q, which the input does not declare", file, a.Text, p)
				}
				if !required[p] && a.If != p {
					t.Errorf("%s: %q passes optional input %q always; want {arg, if: %s}", file, a.Text, p, p)
				}
				prefix := a.Text[:strings.Index(a.Text, n[0])]
				bound := strings.HasPrefix(prefix, "-") && strings.Contains(prefix, "=")
				if !operands && !bound {
					t.Errorf("%s: %q puts input %q before \"--\" outside a bound option value", file, a.Text, p)
				}
			}
			if a.If == "" && a.Text == "--" {
				operands = true
			}
		}
		for p := range m.Schema.Input.Properties {
			if !used[p] {
				t.Errorf("%s: input %q reaches no argument", file, p)
			}
		}
	}
}

// Every flag a capability file passes exists on the trvl command it calls,
// and an operand count matches what the command accepts.
func TestCapabilityManifestsPassRealFlags(t *testing.T) {
	for file, m := range loadManifests(t) {
		args := m.Providers.Primary.Config.Args
		if len(args) == 0 || args[0].If != "" {
			t.Errorf("%s: the first argument must be the subcommand", file)
			continue
		}
		cmd, rest, err := rootCmd.Find([]string{args[0].Text})
		if err != nil || cmd == rootCmd || len(rest) != 0 {
			t.Errorf("%s: %q is not a trvl command (%v)", file, args[0].Text, err)
			continue
		}
		var operands []string
		afterDashes := false
		for _, a := range args[1:] {
			if afterDashes {
				operands = append(operands, a.Text)
				continue
			}
			if a.If == "" && a.Text == "--" {
				afterDashes = true
				continue
			}
			if !strings.HasPrefix(a.Text, "--") {
				t.Errorf("%s: %q before \"--\" is not a --flag", file, a.Text)
				continue
			}
			name, _, _ := strings.Cut(strings.TrimPrefix(a.Text, "--"), "=")
			if cmd.Flags().Lookup(name) == nil && cmd.InheritedFlags().Lookup(name) == nil {
				t.Errorf("%s: trvl %s has no --%s", file, cmd.Name(), name)
			}
		}
		if cmd.Args != nil {
			if err := cmd.Args(cmd, slices.Clone(operands)); err != nil {
				t.Errorf("%s: trvl %s refuses %d operands %v: %v", file, cmd.Name(), len(operands), operands, err)
			}
		}
	}
}
