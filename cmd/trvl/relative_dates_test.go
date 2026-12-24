package main

import (
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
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
	// A date named only as a flag's value in the usage line is not positional.
	disc := &cobra.Command{Use: "disc [--from DATE] [--until DATE] [flags]", Run: run}
	disc.Flags().String("from", "", "Start (YYYY-MM-DD)")
	// Optional leading argument: with two arguments the date is the second.
	fl := &cobra.Command{Use: "fl [ORIGIN] DESTINATION DATE", Run: run}
	root.AddCommand(trip, note, disc, fl)
	return root
}

func TestResolveCLIDatesRewritesDateInputsOnly(t *testing.T) {
	now := time.Date(2026, 12, 12, 18, 30, 0, 0, time.UTC)
	root := relativeDateTree()

	trip, _, _ := root.Find([]string{"trip"})
	if err := trip.ParseFlags([]string{"--return", "Tomorrow", "--city", "today"}); err != nil {
		t.Fatal(err)
	}
	// Three arguments: only the DATE slot is a date; DESTINATION is a place.
	args := []string{"HEL", "today", "TODAY"}
	resolveCLIDates(trip, args, now)
	if want := []string{"HEL", "today", "2026-12-12"}; !reflect.DeepEqual(args, want) {
		t.Errorf("args = %v, want %v", args, want)
	}
	if got, _ := trip.Flags().GetString("return"); got != "2026-12-13" {
		t.Errorf("--return = %q, want 2026-12-13", got)
	}
	if got, _ := trip.Flags().GetString("city"); got != "today" {
		t.Errorf("--city = %q: a flag with no date text must stay as typed", got)
	}
	// Two arguments: the optional DATE is the one left out.
	two := []string{"HEL", "today"}
	resolveCLIDates(trip, two, now)
	if want := []string{"HEL", "today"}; !reflect.DeepEqual(two, want) {
		t.Errorf("two args = %v, want %v (no date given)", two, want)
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

	// [ORIGIN] DESTINATION DATE with two arguments: ORIGIN is the one left out.
	fl, _, _ := root.Find([]string{"fl"})
	pair := []string{"Tallinn", "tomorrow"}
	resolveCLIDates(fl, pair, now)
	if want := []string{"Tallinn", "2026-12-13"}; !reflect.DeepEqual(pair, want) {
		t.Errorf("fl args = %v, want %v", pair, want)
	}
	triple := []string{"today", "Tallinn", "today"}
	resolveCLIDates(fl, triple, now)
	if want := []string{"today", "Tallinn", "2026-12-12"}; !reflect.DeepEqual(triple, want) {
		t.Errorf("fl args = %v, want %v", triple, want)
	}

	// A date flag the user did not pass is left alone, Changed included.
	fresh := relativeDateTree()
	tripAgain, _, _ := fresh.Find([]string{"trip"})
	resolveCLIDates(tripAgain, []string{"HEL", "x"}, now)
	if tripAgain.Flags().Lookup("return").Changed {
		t.Error("an unpassed --return was marked changed")
	}
}

// find and hunt: with two arguments the second is the DESTINATION (ORIGIN
// DESTINATION); only a third argument is a date. A destination called "today"
// must stay a destination.
func TestFindAndHuntOnlyRewriteTheThirdArgument(t *testing.T) {
	now := time.Date(2026, 12, 12, 18, 30, 0, 0, time.UTC)
	for _, cmd := range []*cobra.Command{findCmd(), huntCmd()} {
		for _, c := range []struct{ in, want []string }{
			{[]string{"today"}, []string{"today"}},
			{[]string{"AMS", "today"}, []string{"AMS", "today"}},
			{[]string{"home", "PRG", "tomorrow"}, []string{"home", "PRG", "2026-12-13"}},
			{[]string{"today", "today", "today"}, []string{"today", "today", "2026-12-12"}},
		} {
			args := append([]string(nil), c.in...)
			resolveCLIDates(cmd, args, now)
			if !reflect.DeepEqual(args, c.want) {
				t.Errorf("%s %v -> %v, want %v", cmd.Name(), c.in, args, c.want)
			}
		}
	}
}

// A value that packs several dates is resolved part by part with the same
// clock: a travel window written as two words, a candidate record whose date
// fields sit between other fields. Fields that are not dates stay as typed.
func TestResolveCLIDatesCompositeInputs(t *testing.T) {
	now := time.Date(2026, 12, 12, 18, 30, 0, 0, time.UTC)
	dest, _, err := rootCmd.Find([]string{"destination"})
	if err != nil || dest == rootCmd {
		t.Fatalf("no destination command: %v", err)
	}
	if err := dest.Flags().Set("dates", "today, tomorrow"); err != nil {
		t.Fatal(err)
	}
	resolveCLIDates(dest, nil, now)
	if got, _ := dest.Flags().GetString("dates"); got != "2026-12-12, 2026-12-13" {
		t.Errorf("destination --dates = %q, want both words resolved", got)
	}
	_ = dest.Flags().Set("dates", "")

	// multi-city --dates is a list: START,END or the flag given twice.
	mc, _, err := rootCmd.Find([]string{"multi-city"})
	if err != nil || mc == rootCmd {
		t.Fatalf("no multi-city command: %v", err)
	}
	// The command is shared by the package's tests; start from an empty list.
	list, ok := mc.Flags().Lookup("dates").Value.(pflag.SliceValue)
	if !ok {
		t.Fatal("multi-city --dates is not a list flag")
	}
	_ = list.Replace(nil)
	if err := mc.Flags().Set("dates", "today,tomorrow"); err != nil {
		t.Fatal(err)
	}
	resolveCLIDates(mc, nil, now)
	if got, _ := mc.Flags().GetStringSlice("dates"); !slices.Equal(got, []string{"2026-12-12", "2026-12-13"}) {
		t.Errorf("multi-city --dates = %q, want both words resolved", got)
	}
	_ = list.Replace(nil)

	score, _, _ := rootCmd.Find([]string{"opportunity-score"})
	args := []string{"today:today:tomorrow:90:70:95", "ROM:2026-07-01:2026-07-08:60:80:75"}
	resolveCLIDates(score, args, now)
	want := []string{"today:2026-12-12:2026-12-13:90:70:95", "ROM:2026-07-01:2026-07-08:60:80:75"}
	if !reflect.DeepEqual(args, want) {
		t.Errorf("opportunity-score args = %v, want %v", args, want)
	}
}

// A boolean flag in a usage line takes no value, so the word after it is the
// next positional argument, not the flag's value.
func TestUsageLineBooleanFlagTakesNoValue(t *testing.T) {
	now := time.Date(2026, 12, 12, 18, 30, 0, 0, time.UTC)
	cmd := &cobra.Command{Use: "x --verbose DATE", Run: func(*cobra.Command, []string) {}}
	cmd.Flags().Bool("verbose", false, "chatty")
	args := []string{"today"}
	resolveCLIDates(cmd, args, now)
	if args[0] != "2026-12-12" {
		t.Errorf("DATE after a boolean flag = %q, want 2026-12-12", args[0])
	}
	valued := &cobra.Command{Use: "y --from DATE", Run: func(*cobra.Command, []string) {}}
	valued.Flags().String("from", "", "Start (YYYY-MM-DD)")
	words := []string{"today"}
	resolveCLIDates(valued, words, now)
	if words[0] != "today" {
		t.Errorf("a value flag's DATE was read as positional: %v", words)
	}
}

// One timestamp serves resolution and validation for the whole invocation.
func TestCLIValidationUsesTheInvocationClock(t *testing.T) {
	t.Cleanup(func() { setCLIClock(time.Time{}) })
	setCLIClock(time.Date(2030, 6, 15, 12, 0, 0, 0, time.UTC))
	if err := validateCLIDate("2030-06-14"); err == nil {
		t.Error("a date past at the invocation clock was accepted")
	}
	if err := validateCLIDate("2030-06-15"); err != nil {
		t.Errorf("the invocation clock's own day was rejected: %v", err)
	}
	if err := validateCLIDateRange("2030-06-15", "2030-06-14"); err == nil {
		t.Error("an end before the start was accepted")
	}

	// The root takes the clock once, before the command runs.
	setCLIClock(time.Time{})
	before := time.Now()
	probe := &cobra.Command{Use: "probe", Run: func(*cobra.Command, []string) {}}
	root := &cobra.Command{Use: "demo", SilenceUsage: true, SilenceErrors: true}
	root.PersistentPreRun = rootCmd.PersistentPreRun
	root.AddCommand(probe)
	root.SetArgs([]string{"probe"})
	if _, err := root.ExecuteC(); err != nil {
		t.Fatal(err)
	}
	got := cliNow()
	if got.Before(before) || got.After(time.Now()) {
		t.Errorf("cliNow() = %v, want an instant taken by the root's PersistentPreRun", got)
	}
}

func TestUsageArgsParsing(t *testing.T) {
	for use, want := range map[string][]string{
		"flights [ORIGIN] DESTINATION DATE":                     {"ORIGIN", "DESTINATION", "DATE"},
		"cars PICKUP_LOCATION PICKUP_DATE DROPOFF_DATE":         {"PICKUP_LOCATION", "PICKUP_DATE", "DROPOFF_DATE"},
		"discover --from DATE --until DATE --budget NNN":        nil,
		"disc [--from DATE] [flags]":                            nil,
		"x [--verbose] NAME":                                    {"NAME"},
		"arbitrage-report <origin> <destination> <depart-date>": {"origin", "destination", "depart-date"},
		"many NAME DATE...":                                     {"NAME", "DATE"},
		"plain":                                                 nil,
	} {
		var got []string
		for _, a := range usageArgs(use) {
			got = append(got, a.Token)
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("usageArgs(%q) = %v, want %v", use, got, want)
		}
	}
}

// The wiring is the root's own PersistentPreRun: run a probe subcommand of a
// throwaway root that carries it, and see the ISO dates in the probe's Run.
// (Executing the production root would add cobra's help and completion commands
// to it, which the subcommand-count test counts.)
func TestRootRewritesDatesBeforeAnyCommand(t *testing.T) {
	if rootCmd.PersistentPreRun == nil {
		t.Fatal("the root has no PersistentPreRun")
	}
	var seenArgs []string
	var seenFlag string
	probe := &cobra.Command{Use: "probe PLACE DATE", Args: cobra.ExactArgs(2), Run: func(cmd *cobra.Command, args []string) {
		seenArgs = append([]string(nil), args...)
		seenFlag, _ = cmd.Flags().GetString("until")
	}}
	probe.Flags().String("until", "", "Last day (YYYY-MM-DD)")
	root := &cobra.Command{Use: "demo", SilenceUsage: true, SilenceErrors: true}
	root.PersistentPreRun = rootCmd.PersistentPreRun
	root.AddCommand(probe)
	root.SetArgs([]string{"probe", "today", "tomorrow", "--until", "today"})
	if _, err := root.ExecuteC(); err != nil {
		t.Fatal(err)
	}
	// The words were resolved with the clock the root took for this run.
	today := cliNow().Format("2006-01-02")
	tomorrow := cliNow().AddDate(0, 0, 1).Format("2006-01-02")
	if len(seenArgs) != 2 || seenArgs[0] != "today" || seenArgs[1] != tomorrow {
		t.Errorf("probe args = %v, want [today %s]", seenArgs, tomorrow)
	}
	if seenFlag != today {
		t.Errorf("probe --until = %q, want %s", seenFlag, today)
	}

	// No other command may define a PersistentPreRun: it would replace the root's.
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
