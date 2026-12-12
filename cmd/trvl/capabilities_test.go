package main

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/spf13/cobra"
)

// sampleTree is a small tree with one of everything capabilities must handle:
// a visible command with local and persistent flags, a hidden command, a
// hidden flag, and a child that inherits its parent's persistent flag.
func sampleTree() *cobra.Command {
	root := &cobra.Command{Use: "demo", Short: "root"}
	root.PersistentFlags().String("format", "table", "output format")

	run := func(*cobra.Command, []string) {}
	find := &cobra.Command{Use: "find", Short: "Find things", Run: run}
	find.Flags().Int("limit", 5, "how many")
	find.Flags().String("secret", "", "not for display")
	_ = find.Flags().MarkHidden("secret")
	find.Flags().String("cache", "/home/someone/.demo/cache", "cache path")
	find.PersistentFlags().Bool("fast", false, "go fast")
	find.PersistentFlags().Bool("trace", false, "trace calls")
	child := &cobra.Command{Use: "sub", Short: "A child", Run: run}
	// The child's own flag shadows the parent's persistent one of the same name.
	child.Flags().String("fast", "x", "own")
	find.AddCommand(child)

	old := &cobra.Command{Use: "old", Short: "gone", Hidden: true, Run: run}
	root.AddCommand(find, old)

	// Cobra adds these when a command runs. Add them here so the exclusions
	// below are really exercised.
	root.InitDefaultHelpCmd()
	root.InitDefaultCompletionCmd()
	for _, c := range []*cobra.Command{root, find, child, old} {
		c.InitDefaultHelpFlag()
	}
	return root
}

func TestCapabilitiesReportShape(t *testing.T) {
	home := "/home/someone"
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("TRVL_HEADLESS", "")
	disabled := false
	report := buildCapabilities(sampleTree(), "9.9.9", []capProvider{
		{ID: "beta", Category: "hotels", Kind: "optional", Enabled: &disabled},
		{ID: "alpha", Category: "ground", Kind: "builtin"},
	})

	got, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	const want = `{
  "schema_version": 1,
  "version": "9.9.9",
  "headless": false,
  "global_flags": [
    {
      "name": "format",
      "type": "string",
      "default": "table",
      "usage": "output format"
    }
  ],
  "commands": [
    {
      "name": "find",
      "short": "Find things",
      "flags": [
        {
          "name": "cache",
          "type": "string",
          "default": "~/.demo/cache",
          "usage": "cache path"
        },
        {
          "name": "fast",
          "type": "bool",
          "default": "false",
          "usage": "go fast"
        },
        {
          "name": "limit",
          "type": "int",
          "default": "5",
          "usage": "how many"
        },
        {
          "name": "trace",
          "type": "bool",
          "default": "false",
          "usage": "trace calls"
        }
      ]
    },
    {
      "name": "find sub",
      "short": "A child",
      "flags": [
        {
          "name": "fast",
          "type": "string",
          "default": "x",
          "usage": "own"
        },
        {
          "name": "trace",
          "type": "bool",
          "default": "false",
          "usage": "trace calls",
          "inherited": true
        }
      ]
    }
  ],
  "providers": [
    {
      "id": "alpha",
      "category": "ground",
      "kind": "builtin"
    },
    {
      "id": "beta",
      "category": "hotels",
      "kind": "optional",
      "enabled": false
    }
  ]
}`
	if string(got) != want {
		t.Errorf("capabilities shape changed.\n got: %s\nwant: %s", got, want)
	}
}

func TestCapabilitiesReportsHeadlessState(t *testing.T) {
	t.Setenv("TRVL_HEADLESS", "1")
	if !buildCapabilities(sampleTree(), "1", nil).Headless {
		t.Error("headless = false under TRVL_HEADLESS=1")
	}
}

// The command prints JSON whatever --format says.
func TestCapabilitiesCommandPrintsJSONWhateverTheFormat(t *testing.T) {
	old := format
	t.Cleanup(func() { format = old })
	format = "table"
	var buf bytes.Buffer
	c := capabilitiesCmd()
	c.SetOut(&buf)
	if err := c.RunE(c, nil); err != nil {
		t.Fatal(err)
	}
	var rep capabilitiesReport
	if err := json.Unmarshal(buf.Bytes(), &rep); err != nil || rep.SchemaVersion != 1 {
		t.Fatalf("not the capabilities JSON under --format table: %v\n%s", err, buf.String())
	}
}

// The production tree and providers: a command, a flag, a global flag and one
// provider of each kind that this binary really has.
func TestCapabilitiesCommandOnTheProductionRoot(t *testing.T) {
	t.Setenv("TRVL_HEADLESS", "")
	// The command is registered on the production root. It is not executed
	// through the root: running the root adds cobra's help and completion
	// commands to it, which other tests count.
	if c, _, err := rootCmd.Find([]string{"capabilities"}); err != nil || c.Name() != "capabilities" {
		t.Fatalf("capabilities is not registered on the root: %v", err)
	}
	provs, err := capabilityProviders()
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(buildCapabilities(rootCmd, Version, provs))
	if err != nil {
		t.Fatal(err)
	}
	out := string(raw)
	var rep capabilitiesReport
	if err := json.Unmarshal([]byte(out), &rep); err != nil {
		t.Fatalf("not JSON: %v\n%s", err, out)
	}
	if rep.SchemaVersion != 1 || rep.Version == "" {
		t.Errorf("schema_version %d, version %q", rep.SchemaVersion, rep.Version)
	}
	names := map[string]capCommand{}
	for _, c := range rep.Commands {
		names[c.Name] = c
	}
	flights, ok := names["flights"]
	if !ok {
		t.Fatalf("no flights command in %d commands", len(rep.Commands))
	}
	hasFlag := false
	for _, f := range flights.Flags {
		hasFlag = hasFlag || f.Name == "provider"
		if f.Name == "help" {
			t.Errorf("the help flag is listed on flights")
		}
	}
	if !hasFlag {
		t.Error("flights has no provider flag")
	}
	for name := range names {
		if strings.HasPrefix(name, "help") || strings.HasPrefix(name, "completion") {
			t.Errorf("generated command %q listed", name)
		}
	}
	if _, hidden := names["hunt"]; hidden {
		t.Error("hidden command hunt is listed")
	}
	globals := map[string]bool{}
	for _, f := range rep.GlobalFlags {
		globals[f.Name] = true
	}
	if !globals["format"] || !globals["timeout"] || globals["help"] {
		t.Errorf("global flags = %v", globals)
	}
	kinds := map[string]bool{}
	for _, p := range rep.Providers {
		kinds[p.Category+"/"+p.ID+"/"+p.Kind] = true
	}
	for _, want := range []string{"ground/flixbus/builtin", "flights/ryanair/builtin", "hotels/booking/builtin"} {
		if !kinds[want] {
			t.Errorf("provider %s missing", want)
		}
	}
	optional := 0
	for _, p := range rep.Providers {
		if p.Kind == "optional" && p.Enabled != nil {
			optional++
		}
	}
	if optional == 0 {
		t.Error("no optional provider with an enabled state listed")
	}
	for i := 1; i < len(rep.Providers); i++ {
		a, b := rep.Providers[i-1], rep.Providers[i]
		if a.Category+a.ID+a.Kind > b.Category+b.ID+b.Kind {
			t.Errorf("providers are not sorted at %d: %v then %v", i, a, b)
			break
		}
	}
}

// A default under the home directory shows as ~; a sibling directory, a path
// that only mentions the home path and an unrelated path stay as they are. A
// home that is a filesystem root, or ends in a separator, does not corrupt
// anything.
func TestTildePathsReplacesOnlyALeadingHomeSegment(t *testing.T) {
	for home, cases := range map[string]map[string]string{
		"/home/someone": {
			"/home/someone":              "~",
			"/home/someone/.demo/cache":  "~/.demo/cache",
			"/home/someone2/.demo/cache": "/home/someone2/.demo/cache",
			"/srv/data/home/someone/x":   "/srv/data/home/someone/x",
			"prefix:/home/someone/.demo": "prefix:/home/someone/.demo",
			"table":                      "table",
			"":                           "",
		},
		"/home/someone/": {
			"/home/someone/.demo": "~/.demo",
			"/home/someone":       "~",
		},
		"/": {
			"/tmp/cache": "/tmp/cache",
			"/":          "/",
			"table":      "table",
		},
		"": {
			"/tmp/cache": "/tmp/cache",
		},
	} {
		t.Setenv("HOME", home)
		t.Setenv("USERPROFILE", home)
		for in, want := range cases {
			if got := tildePaths(in); got != want {
				t.Errorf("HOME=%q: tildePaths(%q) = %q, want %q", home, in, got, want)
			}
		}
	}
}
