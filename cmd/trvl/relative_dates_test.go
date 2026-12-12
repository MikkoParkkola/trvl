package main

import (
	"strings"
	"testing"
	"time"

	"github.com/spf13/cobra"
)

// MIK-11198: a date input written as today or tomorrow is rewritten to an ISO
// date once, before any command code runs.

func relativeDateTree() *cobra.Command {
	root := &cobra.Command{Use: "demo"}
	run := func(*cobra.Command, []string) {}
	// Positional date in the usage line, one date flag, one flag that is not a date.
	trip := &cobra.Command{Use: "trip ORIGIN DESTINATION [DATE]", Run: run}
	trip.Flags().String("return", "", "Return date (YYYY-MM-DD)")
	trip.Flags().String("city", "", "A city name")
	// No date anywhere in the usage line: positional words stay as they are.
	note := &cobra.Command{Use: "note TEXT", Run: run}
	// A date named only in a flag description of the usage line is not positional.
	disc := &cobra.Command{Use: "disc --from DATE --until DATE", Run: run}
	disc.Flags().String("from", "", "Start (YYYY-MM-DD)")
	root.AddCommand(trip, note, disc)
	return root
}

func TestResolveCLIDatesRewritesDateInputsOnly(t *testing.T) {
	now := time.Date(2026, 12, 12, 18, 30, 0, 0, time.UTC)
	root := relativeDateTree()

	trip, _, _ := root.Find([]string{"trip"})
	if err := trip.ParseFlags([]string{"--return", "Tomorrow", "--city", "today"}); err != nil {
		t.Fatal(err)
	}
	args := []string{"HEL", "TODAY"}
	resolveCLIDates(trip, args, now)
	if args[0] != "HEL" || args[1] != "2026-12-12" {
		t.Errorf("args = %v, want [HEL 2026-12-12]", args)
	}
	if got, _ := trip.Flags().GetString("return"); got != "2026-12-13" {
		t.Errorf("--return = %q, want 2026-12-13", got)
	}
	if got, _ := trip.Flags().GetString("city"); got != "today" {
		t.Errorf("--city = %q: a flag with no date text must stay as typed", got)
	}

	note, _, _ := root.Find([]string{"note"})
	words := []string{"today"}
	resolveCLIDates(note, words, now)
	if words[0] != "today" {
		t.Errorf("a command with no date argument rewrote %q", words[0])
	}

	disc, _, _ := root.Find([]string{"disc"})
	if err := disc.ParseFlags([]string{"--from", "today"}); err != nil {
		t.Fatal(err)
	}
	flagWords := []string{"today"}
	resolveCLIDates(disc, flagWords, now)
	if got, _ := disc.Flags().GetString("from"); got != "2026-12-12" {
		t.Errorf("--from = %q, want 2026-12-12", got)
	}
	if flagWords[0] != "today" {
		t.Errorf("DATE after a flag in the usage line is that flag's value, not a positional: %v", flagWords)
	}
}

// The wiring is on the production root: every command's run goes through it, so
// the rewrite happens once, before the command's own code.
func TestRootRewritesDatesBeforeAnyCommand(t *testing.T) {
	if rootCmd.PersistentPreRun == nil {
		t.Fatal("the root has no PersistentPreRun")
	}
	var walk func(c *cobra.Command)
	walk = func(c *cobra.Command) {
		for _, ch := range c.Commands() {
			if ch.PersistentPreRun != nil || ch.PersistentPreRunE != nil {
				t.Errorf("%s defines its own PersistentPreRun, which would replace the root's and skip the rewrite", ch.CommandPath())
			}
			walk(ch)
		}
	}
	walk(rootCmd)
	if !strings.Contains(isoDateText, "YYYY-MM-DD") {
		t.Error("the date marker changed")
	}
}
