package main

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

// dateLikeName is what a date input's name looks like.
var dateLikeName = regexp.MustCompile(`(?i)date|depart|return|check-?in|check-?out|start|end|until|window|when|day`)

// dateLikeFlagName also counts the bare words from and to, which name a date on
// some flags and a place on others.
var dateLikeFlagName = regexp.MustCompile(`(?i)date|depart|return|check-?in|check-?out|start|end|until|window|when|day|around|^(from|to)$`)

// notADate lists string flags whose name looks like a date but whose value is
// not a calendar date, each with the reason. A stale entry fails the test.
// Key: command path + " --" + flag name.
var notADate = map[string]string{
	"trvl flights --depart":        "a time of day",
	"trvl flights --return-depart": "a time of day",
	"trvl flights --return-arrive": "a time of day",
	"trvl route --depart-after":    "a time of day or a full date-time, not a calendar date",
	"trvl trips add-leg --start":   "a date-time with a time of day, stored as given",
	"trvl trips add-leg --end":     "a date-time with a time of day, stored as given",
	"trvl deals --from":            "origin airports or cities, not a date",
	"trvl profile add --from":      "an origin, an IATA code or a city",
	"trvl profile add --to":        "a destination, an IATA code or a city",
	"trvl trips add-leg --from":    "an origin city or location",
	"trvl trips add-leg --to":      "a destination city or location",
	"trvl when --to":               "a destination city or IATA code",
}

// notADatePositional is the same list for usage-line tokens. Key: command path
// + " " + the token as written.
var notADatePositional = map[string]string{
	"trvl opportunity-score dest:depart:return:profile:request:deal": "one colon-separated record; its depart and return fields are rewritten, the rest stay as typed",
}

// unsupportedDateShape names a usage-line shape that dateSlots does not
// understand, next to a date: a variadic argument, or a bracket group that
// spans several tokens ([ORIGIN DESTINATION]). "" means the line is fine. No
// real command has either shape today; this makes adding one fail loudly
// instead of silently skipping the rewrite.
func unsupportedDateShape(c *cobra.Command) string {
	return unsupportedShapeOf(c.Use, usageArgsOf(c))
}

func unsupportedShapeOf(use string, args []usageArg) string {
	hasDate := false
	for _, a := range args {
		hasDate = hasDate || a.Date
	}
	if !hasDate {
		return ""
	}
	for _, a := range args {
		if a.Variadic {
			return fmt.Sprintf("usage %q has a variadic argument next to a date; dateSlots does not support that shape", use)
		}
	}
	open := false
	for _, tok := range strings.Fields(use) {
		isFlag := strings.HasPrefix(strings.Trim(tok, "[]"), "-")
		if strings.HasPrefix(tok, "[") && !strings.HasSuffix(tok, "]") && !isFlag {
			open = true
			continue
		}
		if open && strings.HasSuffix(tok, "]") {
			return fmt.Sprintf("usage %q has a multi-token optional group next to a date; dateSlots does not support that shape", use)
		}
	}
	return ""
}

func TestUnsupportedDateShapeIsDetected(t *testing.T) {
	for use, wantProblem := range map[string]bool{
		"flights [ORIGIN] DESTINATION DATE":   false,
		"disc [--from DATE] [--until DATE]":   false,
		"x PLACE DATE...":                     true,
		"x [ORIGIN] DATE...":                  true,
		"x [ORIGIN DESTINATION] DATE":         true,
		"rail-pass <pass-cost> <leg-cost>...": false,
		"x PLACE...":                          false,
	} {
		if got := unsupportedShapeOf(use, usageArgs(use)) != ""; got != wantProblem {
			t.Errorf("unsupportedShapeOf(%q) problem = %v, want %v", use, got, wantProblem)
		}
	}
}

// TestDateInputsCarryTheMarker is the drift test for relative dates: it uses a
// second signal, independent of the marker that triggers the rewrite. Every
// string flag whose NAME looks like a date must carry the marker in its help
// text (so it is rewritten) or sit on notADate with a reason. A date flag with
// careless help text fails here instead of silently skipping the rewrite.
func TestDateInputsCarryTheMarker(t *testing.T) {
	seen := map[string]bool{}
	seenPos := map[string]bool{}
	var problems []string
	var walk func(c *cobra.Command)
	walk = func(c *cobra.Command) {
		for _, ch := range c.Commands() {
			ch.LocalFlags().VisitAll(func(f *pflag.Flag) {
				if f.Value.Type() != "string" {
					return
				}
				key := ch.CommandPath() + " --" + f.Name
				hasMarker := strings.Contains(f.Usage, isoDateText)
				if !dateLikeFlagName.MatchString(f.Name) {
					return
				}
				if reason, listed := notADate[key]; listed {
					seen[key] = true
					if reason == "" {
						problems = append(problems, key+": allow-list entry without a reason")
					}
					if hasMarker {
						problems = append(problems, key+": listed as not a date, yet its help text has the date marker")
					}
					return
				}
				if !hasMarker {
					problems = append(problems, fmt.Sprintf("%s: name looks like a date, help text lacks %q (usage %q)", key, isoDateText, f.Usage))
				}
			})
			walk(ch)
		}
	}
	walk(rootCmd)
	// The same second signal for positional arguments: a usage-line token whose
	// name looks like a date must be one the rewrite recognises (a DATE token).
	var walkUse func(c *cobra.Command)
	walkUse = func(c *cobra.Command) {
		for _, ch := range c.Commands() {
			if msg := unsupportedDateShape(ch); msg != "" {
				problems = append(problems, ch.CommandPath()+": "+msg)
			}
			for _, a := range usageArgsOf(ch) {
				if a.Date || !dateLikeName.MatchString(a.Token) {
					continue
				}
				key := ch.CommandPath() + " " + a.Token
				if _, listed := notADatePositional[key]; listed {
					seenPos[key] = true
					continue
				}
				problems = append(problems, fmt.Sprintf("%s: usage token %q looks like a date but is not recognised as a date argument", ch.CommandPath(), a.Token))
			}
			walkUse(ch)
		}
	}
	walkUse(rootCmd)
	for key := range notADate {
		if !seen[key] {
			problems = append(problems, key+": stale allow-list entry (no such string flag with a date-like name)")
		}
	}
	for key := range notADatePositional {
		if !seenPos[key] {
			problems = append(problems, key+": stale allow-list entry (no such usage token)")
		}
	}
	sort.Strings(problems)
	for _, p := range problems {
		t.Error(p)
	}
}
