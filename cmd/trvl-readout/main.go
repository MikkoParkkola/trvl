package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"
	"time"
)

const windowDays = 7

func pct(a, b int) string {
	if b == 0 {
		return "n/a"
	}
	return fmt.Sprintf("%.1f%%", 100*float64(a)/float64(b))
}

// printReadout writes the readout: counts only, never an install id.
func printReadout(w io.Writer, r Result) {
	_, _ = fmt.Fprintf(w, "trvl usage readout, UTC days %s to %s (%d days)\n", r.Start, r.End, r.Days)
	_, _ = fmt.Fprintf(w, "installs that sent usage reports: %d; on 2 or more of the days: %d (%s)\n",
		r.Installs, r.ActiveTwoPlus, pct(r.ActiveTwoPlus, r.Installs))
	_, _ = fmt.Fprintf(w, "useful-result rate over search_ capabilities (%d of them): %d of %d calls (%s)\n",
		len(r.SearchNames), r.SearchUseful, r.SearchCalls, pct(r.SearchUseful, r.SearchCalls))
	names := make([]string, 0, len(r.PerCapability))
	for name := range r.PerCapability {
		names = append(names, name)
	}
	sort.Strings(names)
	_, _ = fmt.Fprintln(w, "per capability: calls, useful rate")
	for _, name := range names {
		c := r.PerCapability[name]
		_, _ = fmt.Fprintf(w, "  %-32s %7d  %s\n", name, c.Calls, pct(c.Calls-c.Empty-c.Errors, c.Calls))
	}
	_, _ = fmt.Fprintln(w, "capability mix (share of all calls):")
	for _, m := range r.Mix {
		_, _ = fmt.Fprintf(w, "  %-32s %5.1f%%\n", m.Name, 100*m.Share)
	}
	_, _ = fmt.Fprintf(w, "deduped entries: %d; reports skipped as malformed: %d\n", r.Entries, r.BadRows)
	_, _ = fmt.Fprintln(w, "note: a sender retries a failed upload for up to 14 days, so the latest days can still grow.")
}

func main() { os.Exit(run(os.Args[1:], os.Stdout, os.Stderr, time.Now().UTC())) }

func run(args []string, stdout, stderr io.Writer, now time.Time) int {
	fs := flag.NewFlagSet("trvl-readout", flag.ContinueOnError)
	fs.SetOutput(stderr)
	file := fs.String("ndjson", "", "read the reference receiver's NDJSON file instead of the Analytics Engine")
	today := now.Format(time.DateOnly)
	end := fs.String("end", now.AddDate(0, 0, -1).Format(time.DateOnly), "last UTC day of the window (YYYY-MM-DD)")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	endDay, perr := time.Parse(time.DateOnly, *end)
	if perr != nil || endDay.Format(time.DateOnly) != *end {
		_, _ = fmt.Fprintf(stderr, "trvl-readout: -end %q is not a UTC day (YYYY-MM-DD)\n", *end)
		return 1
	}
	if *end >= today {
		_, _ = fmt.Fprintln(stderr, "trvl-readout: the window may not contain today: its reports are still arriving")
		return 3
	}
	first := endDay.AddDate(0, 0, -(windowDays - 1))
	var rows []Row
	var err error
	if *file != "" {
		var f *os.File
		if f, err = os.Open(*file); err == nil {
			rows, err = ReadNDJSON(f)
			_ = f.Close()
		}
	} else {
		token := os.Getenv("CLOUDFLARE_API_TOKEN")
		switch {
		case token == "":
			err = errors.New("CLOUDFLARE_API_TOKEN is not set (a token with Account Analytics Read)")
		case first.AddDate(0, 0, -samplingSlackDays).Before(now.AddDate(0, 0, -aeRetentionDays)):
			// The sampling check reads from samplingSlackDays before the window.
			err = fmt.Errorf("the window's sampling check starts more than %d days ago: the Analytics Engine may have dropped points", aeRetentionDays)
		default:
			rows, err = readAnalyticsEngine(context.Background(), token, first.Format(time.DateOnly), *end)
		}
	}
	if err != nil {
		_, _ = fmt.Fprintln(stderr, "trvl-readout:", err)
		return 1
	}
	res, err := Compute(rows, *end, windowDays, today)
	var short *WindowError
	if errors.As(err, &short) {
		_, _ = fmt.Fprintln(stderr, "trvl-readout:", err)
		return 3
	}
	if err != nil {
		_, _ = fmt.Fprintln(stderr, "trvl-readout:", err)
		return 1
	}
	var text strings.Builder
	printReadout(&text, res)
	if *file == "" {
		// Only the Analytics Engine is sampled; say which write days were
		// checked and what that check cannot see (see samplingSlackDays).
		_, _ = fmt.Fprintf(&text, "sampling checked for write days %s to %s\n", samplingSpanStart(first.Format(time.DateOnly)), today)
		text.WriteString("Cloudflare may drop points without a trace, so these counts may understate usage by an unknown amount.\n")
	}
	if _, err := io.WriteString(stdout, text.String()); err != nil {
		_, _ = fmt.Fprintln(stderr, "trvl-readout: writing the readout failed:", err)
		return 1
	}
	return 0
}
