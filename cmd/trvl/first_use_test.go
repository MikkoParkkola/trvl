package main

import (
	"bytes"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/spf13/cobra"

	"github.com/MikkoParkkola/trvl/internal/models"
)

var firstUseNow = time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)

// firstUseRoot is a trvl of its own: the test must not change the real one.
func firstUseRoot() *cobra.Command {
	root := &cobra.Command{Use: "trvl", SilenceUsage: true}
	root.PersistentFlags().String("format", "table", "")
	root.AddCommand(baggageCmd(), carsCmd(), dealsCmd(), prefsCmd(), routeCmd(), tripsCmd(), visaCmd(), watchCmd(), weatherCmd())
	helpFirstUse(root, firstUseNow)
	return root
}

func runFirstUse(t *testing.T, args ...string) error {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home) // the home folder on Windows
	root := firstUseRoot()
	root.SetArgs(args)
	root.SetOut(io.Discard)
	root.SetErr(io.Discard)
	return root.Execute()
}

func TestExampleDatesNeverPassed(t *testing.T) {
	text := "  trvl hotels Rome --checkin 2026-06-15 \\\n    --checkout 2026-06-18   # June\n  trvl weekend HEL --month 2026-07\n  (e.g. 2026-08-11T18:25)"
	want := "  trvl hotels Rome --checkin 2027-06-14 \\\n    --checkout 2027-06-17   # June\n  trvl weekend HEL --month 2027-07\n  (e.g. 2027-08-10T18:25)"
	if got := freshExampleDates(text, firstUseNow); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
	later := "  trvl hotels Rome --checkin 2028-06-15"
	if got := freshExampleDates(later, firstUseNow); got != later {
		t.Errorf("a coming date moved: %s", got)
	}
}

// Every command of the real trvl, today and ten years on.
func TestNoCommandShowsAPassedExample(t *testing.T) {
	var walk func(cmd *cobra.Command, now time.Time)
	walk = func(cmd *cobra.Command, now time.Time) {
		for _, l := range strings.Split(freshExampleDates(cmd.Long, now)+"\n"+freshExampleDates(cmd.Example, now), "\n") {
			for _, d := range exampleDate.FindAllString(l, -1) {
				if len(d) == len("2006-01-02") && models.ValidateDateAt(d, now) != nil {
					t.Errorf("%s shows %s on %s", cmd.CommandPath(), l, now.Format("2006-01-02"))
				}
			}
		}
		for _, c := range cmd.Commands() {
			walk(c, now)
		}
	}
	walk(rootCmd, firstUseNow)
	walk(rootCmd, firstUseNow.AddDate(10, 0, 0))
}

func TestWrongWordsShowHowToWriteIt(t *testing.T) {
	for args, want := range map[string]string{
		"cars":                      "write it as: trvl cars PICKUP_LOCATION PICKUP_DATE DROPOFF_DATE [flags]\nExample: trvl cars HEL 2027-",
		"weather":                   "\nExample: trvl weather ",
		"trips show":                "write it as: trvl trips show",
		"trips ad":                  "did you mean add",
		"prefs foo":                 `unknown command "foo" for "trvl prefs"`,
		"watch foo":                 `unknown command "foo" for "trvl watch"`,
		"route HEL DBV 2026-07-01":  "in the past",
		"baggage --formt json":      "unknown flag: --formt. Write it as: trvl baggage [AIRLINE]",
		"baggage finnair ryanair":   "write it as: trvl baggage",
		"baggage \x00British Wings": "unknown airline",
	} {
		words := strings.Fields(args)
		if name, airline, ok := strings.Cut(args, " \x00"); ok {
			words = []string{name, airline}
		}
		if err := runFirstUse(t, words...); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: error = %v, want %q in it", args, err, want)
		}
	}
}

func TestRightWordsStillWork(t *testing.T) {
	// A client's server line with an extra word must still start the server.
	mcp := mcpCmd()
	parent := &cobra.Command{Use: "trvl"}
	parent.AddCommand(mcp)
	helpFirstUse(parent, firstUseNow)
	if mcp.Args(mcp, []string{"stdio"}) != nil {
		t.Error("trvl mcp refuses an extra word")
	}
	if err := mcp.Args(mcp, []string{"isntall"}); err == nil || !strings.Contains(err.Error(), "did you mean install?") {
		t.Errorf("a mistyped install: %v", err)
	}
	for _, words := range [][]string{
		{"baggage", "finnair"}, {"baggage", "BRITISH airways"}, {"baggage", "ay"},
		{"prefs"}, {"trips"}, {"trips", "list"}, {"watch"}, {"visa", "FI", "JP"},
	} {
		captureStdout(t, func() {
			if err := runFirstUse(t, words...); err != nil {
				t.Errorf("%q: %v", words, err)
			}
		})
	}
}

// A script still gets one JSON object for a command written wrong.
func TestWrongWordsAsJSON(t *testing.T) {
	root := firstUseRoot()
	root.SetArgs([]string{"cars", "--format", "json"})
	root.SetErr(io.Discard)
	var out bytes.Buffer
	if executeReportingJSON(root, &out) || strings.Count(out.String(), "\n") != 1 || !strings.Contains(out.String(), `"success":false`) {
		t.Errorf("output = %q, want one JSON object with the failure", out.String())
	}
}
