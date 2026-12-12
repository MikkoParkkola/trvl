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

// notADate lists string flags whose name looks like a date but whose value is
// not a calendar date, each with the reason. A stale entry fails the test.
// Key: command path + " --" + flag name.
var notADate = map[string]string{
	"trvl route --depart-after":  "a time of day or a full date-time, not a calendar date",
	"trvl trips add-leg --start": "a date-time with a time of day, stored as given",
	"trvl trips add-leg --end":   "a date-time with a time of day, stored as given",
}

// notADatePositional is the same list for usage-line tokens. Key: command path
// + " " + the token as written.
var notADatePositional = map[string]string{
	"trvl opportunity-score <dest:depart:return:profile:request:deal>...": "one colon-separated record; the dates inside it are not rewritten",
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
				if f.Value.Type() != "string" || f.Hidden && false {
					return
				}
				key := ch.CommandPath() + " --" + f.Name
				hasMarker := strings.Contains(f.Usage, isoDateText)
				if !dateLikeName.MatchString(f.Name) {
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
			if !hasPositionalDate(ch.Use) {
				skip := false
				for i, tok := range strings.Fields(ch.Use) {
					if i == 0 {
						continue
					}
					if skip {
						skip = false
						continue
					}
					if strings.HasPrefix(tok, "-") {
						skip = !strings.Contains(tok, "=")
						continue
					}
					if dateLikeName.MatchString(tok) && !isDateToken(tok) {
						key := ch.CommandPath() + " " + tok
						if _, listed := notADatePositional[key]; listed {
							seenPos[key] = true
							continue
						}
						problems = append(problems, fmt.Sprintf("%s: usage token %q looks like a date but is not recognised as a date argument", ch.CommandPath(), tok))
					}
				}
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
