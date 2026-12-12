package main

import (
	"strings"
	"time"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/MikkoParkkola/trvl/internal/models"
)

// isoDateText is the marker that says an input is a date. A string flag whose
// help text carries it, and a command whose usage line names a DATE argument,
// accept "today" and "tomorrow" (MIK-11198). Nothing is listed by hand: a new
// date input gets the behaviour by writing its help text the way every other
// date input does, and TestDateInputsCarryTheMarker fails for one that does
// not.
const isoDateText = "YYYY-MM-DD"

// resolveCLIDates rewrites today and tomorrow in the command's date inputs to
// ISO dates, in the zone of now. It runs once, from the root's
// PersistentPreRun, before any command code, so a command and its output only
// ever see ISO dates. args is edited in place: cobra hands the same slice to
// the command's Run.
func resolveCLIDates(cmd *cobra.Command, args []string, now time.Time) {
	cmd.Flags().VisitAll(func(f *pflag.Flag) {
		if f.Value.Type() != "string" || !strings.Contains(f.Usage, isoDateText) {
			return
		}
		cur := f.Value.String()
		if resolved := models.ResolveDate(cur, now); resolved != cur {
			_ = cmd.Flags().Set(f.Name, resolved)
		}
	})
	if hasPositionalDate(cmd.Use) {
		for i := range args {
			args[i] = models.ResolveDate(args[i], now)
		}
	}
}

// hasPositionalDate reports whether a usage line names a date among its
// positional arguments: a token such as DATE, PICKUP_DATE or <depart-date>.
// A token that is the value of a flag written in the usage line (--from DATE)
// does not count.
func hasPositionalDate(use string) bool {
	tokens := strings.Fields(use)
	if len(tokens) == 0 {
		return false
	}
	skipValue := false
	for _, tok := range tokens[1:] {
		if skipValue {
			skipValue = false
			continue
		}
		if strings.HasPrefix(tok, "-") {
			skipValue = !strings.Contains(tok, "=")
			continue
		}
		if isDateToken(tok) {
			return true
		}
	}
	return false
}

// isDateToken reports whether a positional token of a usage line names a date:
// DATE, PICKUP_DATE, <depart-date>, W1_DEPART, CHECKIN and the like. A token
// that packs several fields into one value (a:b:c) is not a single date.
func isDateToken(tok string) bool {
	if strings.Contains(tok, ":") {
		return false
	}
	up := strings.ToUpper(tok)
	for _, w := range []string{"DATE", "DEPART", "RETURN", "CHECKIN", "CHECKOUT"} {
		if strings.Contains(up, w) {
			return true
		}
	}
	return false
}
