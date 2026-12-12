package main

import (
	"fmt"
	"sort"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/MikkoParkkola/trvl/internal/models"
)

// allCommands returns the root and every command below it.
func allCommands() []*cobra.Command {
	out := []*cobra.Command{rootCmd}
	var add func(*cobra.Command)
	add = func(c *cobra.Command) {
		for _, ch := range c.Commands() {
			out = append(out, ch)
			add(ch)
		}
	}
	add(rootCmd)
	return out
}

// The marker constant is one value, shared with the MCP side.
func TestDateMarkerIsTheSharedConstant(t *testing.T) {
	if isoDateText != models.ISODateMarker {
		t.Errorf("isoDateText = %q, want models.ISODateMarker %q", isoDateText, models.ISODateMarker)
	}
}

// Converse of the name check: a string flag whose help promises a date must
// have a name that reads as one, or be listed with a reason. The root counts.
func TestFlagsThatPromiseADateLookLikeOne(t *testing.T) {
	var problems []string
	for _, c := range allCommands() {
		c.LocalFlags().VisitAll(func(f *pflag.Flag) {
			if f.Value.Type() != "string" || !strings.Contains(f.Usage, models.ISODateMarker) {
				return
			}
			key := c.CommandPath() + " --" + f.Name
			if !dateLikeFlagName.MatchString(f.Name) && !composite(f.Usage) {
				problems = append(problems, fmt.Sprintf("%s: help promises a date, name does not read as one (usage %q)", key, f.Usage))
			}
		})
	}
	sort.Strings(problems)
	for _, p := range problems {
		t.Error(p)
	}
}

// composite reports whether a flag's help describes a list of dates.
func composite(usage string) bool {
	return strings.Contains(usage, models.ISODateMarker+",")
}

// Every allow-list entry for a positional token carries a reason.
func TestPositionalAllowListEntriesHaveReasons(t *testing.T) {
	for key, reason := range notADatePositional {
		if strings.TrimSpace(reason) == "" {
			t.Errorf("%s: allow-list entry without a reason", key)
		}
	}
}

// A list-valued flag has to be one the rewrite understands: the usage text says
// YYYY-MM-DD,YYYY-MM-DD and the value is split on commas. Any other separator
// would pass the word through unresolved, so it must not appear.
func TestListValuedDateFlagsUseCommas(t *testing.T) {
	for _, c := range allCommands() {
		c.LocalFlags().VisitAll(func(f *pflag.Flag) {
			if f.Value.Type() != "string" {
				return
			}
			for _, sep := range []string{";", "|", "/"} {
				if strings.Contains(f.Usage, models.ISODateMarker+sep+models.ISODateMarker) {
					t.Errorf("%s --%s joins dates with %q, which the rewrite does not split on", c.CommandPath(), f.Name, sep)
				}
			}
		})
	}
}
