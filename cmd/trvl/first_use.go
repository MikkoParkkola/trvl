package main

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/MikkoParkkola/trvl/internal/models"
)

// helpFirstUse makes the help texts and refusals of root and everything below
// it useful to someone who types a command for the first time (MIK-12035):
//   - no date in an example has passed
//   - a command written wrong says how to write it, with an example
//   - a word that is no subcommand is refused, not ignored
//   - a date argument that has passed is refused before any search
//
// main calls it, so generated documents keep the texts as written.
func helpFirstUse(root *cobra.Command, now time.Time) {
	for _, cmd := range root.Commands() {
		helpFirstUse(cmd, now)
	}
	root.Long = freshExampleDates(root.Long, now)
	root.Example = freshExampleDates(root.Example, now)
	root.LocalFlags().VisitAll(func(f *pflag.Flag) { f.Usage = freshExampleDates(f.Usage, now) })
	if !root.HasParent() {
		// Every command below takes this one.
		root.SetFlagErrorFunc(func(cmd *cobra.Command, err error) error {
			return fmt.Errorf("%w. Write it as: %s", err, howToWrite(cmd))
		})
		return
	}

	check := root.Args
	if check == nil && root.HasSubCommands() {
		check = func(cmd *cobra.Command, args []string) error {
			if len(args) == 0 {
				return nil
			}
			hint := didYouMean(cmd, args[0])
			if hint == "" {
				hint = fmt.Sprintf("see '%s --help'", cmd.CommandPath())
			}
			return fmt.Errorf("unknown command %q for %q; %s", args[0], cmd.CommandPath(), hint)
		}
		if !root.Runnable() {
			// cobra checks the arguments of runnable commands only.
			root.RunE = func(cmd *cobra.Command, _ []string) error { return cmd.Help() }
		}
	}
	root.Args = func(cmd *cobra.Command, args []string) error {
		if check != nil {
			if err := check(cmd, args); err != nil {
				if strings.Contains(err.Error(), "arg(s)") { // cobra's count of words
					return fmt.Errorf("write it as: %s", howToWrite(cmd))
				}
				return err
			}
		}
		if err := cmd.ValidateRequiredFlags(); err != nil {
			return fmt.Errorf("%w. Write it as: %s", err, howToWrite(cmd))
		}
		for _, i := range dateSlots(cmd, len(args)) {
			if _, err := models.ParseDate(args[i]); err != nil {
				continue // a place, or a date the command reads itself
			}
			if err := models.ValidateDateAt(args[i], now); err != nil {
				return err
			}
		}
		return nil
	}
}

// didYouMean names the subcommands of cmd that look like word, or is empty.
func didYouMean(cmd *cobra.Command, word string) string {
	if cmd.SuggestionsMinimumDistance <= 0 {
		cmd.SuggestionsMinimumDistance = 2 // cobra sets it for the root only
	}
	near := cmd.SuggestionsFor(word)
	if len(near) == 0 {
		return ""
	}
	return "did you mean " + strings.Join(near, " or ") + "?"
}

// howToWrite is the command's usage line and its first example.
func howToWrite(cmd *cobra.Command) string {
	line := cmd.UseLine()
	for _, l := range strings.Split(cmd.Long+"\n"+cmd.Example, "\n") {
		l, _, _ = strings.Cut(strings.TrimSpace(l), "  ")
		if l = strings.TrimSpace(strings.TrimSuffix(l, "\\")); strings.HasPrefix(l, cmd.CommandPath()+" ") {
			return line + "\nExample: " + l
		}
	}
	return line
}

var exampleDate = regexp.MustCompile(`\b20\d\d-\d\d(?:-\d\d)?`)

// freshExampleDates moves the dates in a help text into the future when one has
// passed: all by the same number of 52 weeks, so order, lengths of stay and
// weekdays stay as written. Every date in a help text is an example.
func freshExampleDates(text string, now time.Time) string {
	dates := exampleDate.FindAllString(text, -1)
	if len(dates) == 0 {
		return text
	}
	parse := func(s string) (time.Time, string, error) {
		if len(s) == len("2006-01") {
			// The middle of a month moves to the same month.
			t, err := time.Parse("2006-01-02", s+"-15")
			return t, "2006-01", err
		}
		t, err := models.ParseDate(s)
		return t, "2006-01-02", err
	}
	first, _, err := parse(slices.Min(dates))
	if err != nil {
		return text
	}
	days := 0
	for !first.AddDate(0, 0, days).After(now.AddDate(0, 0, 7)) {
		days += 364
	}
	return exampleDate.ReplaceAllStringFunc(text, func(s string) string {
		t, layout, err := parse(s)
		if err != nil {
			return s
		}
		return t.AddDate(0, 0, days).Format(layout)
	})
}
