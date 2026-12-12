package main

import (
	"strings"
	"time"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/MikkoParkkola/trvl/internal/models"
)

// isoDateText is the marker that says an input is a date. A string flag whose
// help text carries it, and a command whose usage line names a date argument,
// accept "today" and "tomorrow" (MIK-11198). Nothing is listed by hand: a new
// date input gets the behaviour by writing its help text the way every other
// date input does, and TestDateInputsCarryTheMarker fails for one that does
// not.
const isoDateText = "YYYY-MM-DD"

// resolveCLIDates rewrites today and tomorrow in the command's date inputs to
// ISO dates, in the zone of now. It runs once, from the root's
// PersistentPreRun, before any command code, so a command and its output only
// ever see ISO dates. args is edited in place: cobra hands the same slice to
// the command's Run. Only the positional slots the usage line names as dates
// are rewritten; a city called today is not a date.
func resolveCLIDates(cmd *cobra.Command, args []string, now time.Time) {
	cmd.Flags().VisitAll(func(f *pflag.Flag) {
		if f.Value.Type() != "string" || !strings.Contains(f.Usage, isoDateText) {
			return
		}
		cur := f.Value.String()
		if resolved := models.ResolveDate(cur, now); resolved != cur {
			// Value.Set, not FlagSet.Set: a flag the user did not pass stays unchanged.
			_ = f.Value.Set(resolved)
		}
	})
	for _, i := range dateSlots(cmd.Use, len(args)) {
		args[i] = models.ResolveDate(args[i], now)
	}
}

// usageArg is one positional argument named in a usage line.
type usageArg struct {
	Token    string
	Date     bool // the token names a date
	Optional bool // written in brackets
	Variadic bool // written with a trailing ...
}

// usageArgs lists the positional arguments of a usage line, in order. The
// command name, flags written in the line (with their values) and the generic
// [flags] and [options] placeholders are skipped.
func usageArgs(use string) []usageArg {
	tokens := strings.Fields(use)
	if len(tokens) == 0 {
		return nil
	}
	var out []usageArg
	skipValue := false
	for _, tok := range tokens[1:] {
		if skipValue {
			skipValue = false
			continue
		}
		variadic := strings.Contains(tok, "...")
		bare := strings.Trim(strings.ReplaceAll(tok, "...", ""), "[]<>")
		if strings.HasPrefix(bare, "-") {
			// A flag. Its value is the next token, unless written --flag=value or
			// the whole flag is bracketed on its own, like [--verbose].
			skipValue = !strings.Contains(bare, "=") && !strings.HasSuffix(tok, "]")
			continue
		}
		if l := strings.ToLower(bare); l == "flags" || l == "options" {
			continue
		}
		out = append(out, usageArg{
			Token:    bare,
			Date:     isDateToken(bare),
			Optional: strings.HasPrefix(tok, "["),
			Variadic: variadic,
		})
	}
	return out
}

// hasPositionalDate reports whether a usage line names a date among its
// positional arguments.
func hasPositionalDate(use string) bool {
	for _, a := range usageArgs(use) {
		if a.Date {
			return true
		}
	}
	return false
}

// dateSlots returns the indexes of the n actual arguments that can be the date
// arguments the usage line names. With fewer arguments than the line names, the
// missing ones are optional; which ones is not always decidable ([ORIGIN]
// DESTINATION [DATE] with two arguments), so every possible assignment counts.
// An argument is only rewritten when it is exactly today or tomorrow, which
// never is a place, so the union is safe.
func dateSlots(use string, n int) []int {
	toks := usageArgs(use)
	slot := map[int]bool{}
	assign := func(kept []usageArg) {
		for i, a := range kept {
			if i >= n {
				break
			}
			if a.Date {
				slot[i] = true
			}
		}
		// A variadic last token covers every remaining argument.
		if len(kept) > 0 && kept[len(kept)-1].Variadic && kept[len(kept)-1].Date {
			for i := len(kept) - 1; i < n; i++ {
				slot[i] = true
			}
		}
	}
	if n >= len(toks) {
		assign(toks)
	} else {
		drop := len(toks) - n
		var optionals []int
		for i, a := range toks {
			if a.Optional {
				optionals = append(optionals, i)
			}
		}
		if len(optionals) < drop {
			return nil // the arguments cannot match the usage line
		}
		var choose func(from int, left int, dropped map[int]bool)
		choose = func(from, left int, dropped map[int]bool) {
			if left == 0 {
				var kept []usageArg
				for i, a := range toks {
					if !dropped[i] {
						kept = append(kept, a)
					}
				}
				assign(kept)
				return
			}
			for j := from; j < len(optionals); j++ {
				dropped[optionals[j]] = true
				choose(j+1, left-1, dropped)
				delete(dropped, optionals[j])
			}
		}
		choose(0, drop, map[int]bool{})
	}
	var out []int
	for i := 0; i < n; i++ {
		if slot[i] {
			out = append(out, i)
		}
	}
	return out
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
