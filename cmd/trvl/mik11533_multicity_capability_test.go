package main

import (
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

// multiCityCapability is the part of the capability file a runner reads.
type multiCityCapability struct {
	Schema struct {
		Input struct {
			Required []string `yaml:"required"`
		} `yaml:"input"`
	} `yaml:"schema"`
	Providers struct {
		Primary struct {
			Config struct {
				Args []string `yaml:"args"`
			} `yaml:"config"`
		} `yaml:"primary"`
	} `yaml:"providers"`
}

var placeholder = regexp.MustCompile(`\{([a-z_]+)\}`)

// runCapability does what a runner does: refuse a call that lacks a required
// key, then replace each {key} the call has (an absent key stays as it is).
func runCapability(c multiCityCapability, params map[string]string) ([]string, bool) {
	for _, k := range c.Schema.Input.Required {
		if _, ok := params[k]; !ok {
			return nil, false
		}
	}
	args := slices.Clone(c.Providers.Primary.Config.Args)
	for i, a := range args {
		for k, v := range params {
			a = strings.ReplaceAll(a, "{"+k+"}", v)
		}
		args[i] = a
	}
	return args, true
}

// The multi-city capability passes the return date to the CLI as the second
// --dates argument, and a call without one is refused by the schema rather than
// reaching the CLI with an unfilled placeholder.
func TestMIK11533_MultiCityCapabilityPassesTheReturnDate(t *testing.T) {
	raw, err := os.ReadFile("../../capabilities/trvl_optimize_multi_city.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var c multiCityCapability
	if err := yaml.Unmarshal(raw, &c); err != nil {
		t.Fatal(err)
	}
	call := map[string]string{"home_airport": "HEL", "cities": "BCN", "depart_date": "2027-07-01", "return_date": "2027-07-21"}

	args, ok := runCapability(c, call)
	dep, ret := slices.Index(args, "--dates=2027-07-01"), slices.Index(args, "--dates=2027-07-21")
	if !ok || dep < 0 || ret < 0 || dep > ret {
		t.Fatalf("args = %v (accepted %v), want --dates=2027-07-01 before --dates=2027-07-21", args, ok)
	}
	for _, a := range args {
		if placeholder.MatchString(a) {
			t.Errorf("arg %q still holds a placeholder", a)
		}
	}

	delete(call, "return_date")
	if args, ok := runCapability(c, call); ok {
		t.Errorf("a call without return_date reached the CLI as %v, want it refused by the schema", args)
	}
}
