package main

import (
	"slices"
	"strconv"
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
const isoDateText = models.ISODateMarker

// cliClock is the instant the root's PersistentPreRun took for this run. The
// words today and tomorrow are resolved against it and every date check reads
// it too, so one run has one clock. Zero means no run started (a test calling a
// command directly): the checks then read the wall clock.
var cliClock time.Time

func setCLIClock(t time.Time) { cliClock = t }

// cliNow is the run's clock.
func cliNow() time.Time {
	if cliClock.IsZero() {
		return time.Now()
	}
	return cliClock
}

// validateCLIDate and validateCLIDateRange are the commands' date checks, on the run's clock.
func validateCLIDate(date string) error { return models.ValidateDateAt(date, cliNow()) }

func validateCLIDateRange(from, to string) error {
	return models.ValidateDateRangeAt(from, to, cliNow())
}

// dateLayoutAnnotation lets a command whose usage line is ambiguous say which
// argument is the date for each argument count, as "count:index" pairs joined
// by ";". find [ORIGIN] DESTINATION [DATE] takes a date only as its third
// argument: with two arguments they are ORIGIN and DESTINATION.
const dateLayoutAnnotation = "trvl.date-layout"

// resolveCLIDates rewrites today and tomorrow in the command's date inputs to
// ISO dates, in the zone of now. It runs once, from the root's
// PersistentPreRun, before any command code, so a command and its output only
// ever see ISO dates. args is edited in place: cobra hands the same slice to
// the command's Run. Only the positional slots the usage line names as dates
// are rewritten; a city called today is not a date.
func resolveCLIDates(cmd *cobra.Command, args []string, now time.Time) {
	cmd.Flags().VisitAll(func(f *pflag.Flag) {
		if !strings.Contains(f.Usage, isoDateText) {
			return
		}
		// A list flag (multi-city --dates, given once as START,END or twice)
		// resolves each of its dates.
		if list, ok := f.Value.(pflag.SliceValue); ok && f.Changed {
			cur := list.GetSlice()
			resolved := make([]string, len(cur))
			for i, d := range cur {
				resolved[i] = models.ResolveDate(d, now)
			}
			if !slices.Equal(resolved, cur) {
				_ = list.Replace(resolved)
			}
			return
		}
		if f.Value.Type() != "string" {
			return
		}
		cur := f.Value.String()
		resolved := models.ResolveDate(cur, now)
		if listOfDates(f.Usage) {
			resolved = models.ResolveDateList(cur, ",", now)
		}
		if resolved != cur {
			// Value.Set, not FlagSet.Set: a flag the user did not pass stays unchanged.
			_ = f.Value.Set(resolved)
		}
	})
	for _, i := range dateSlots(cmd, len(args)) {
		args[i] = models.ResolveDate(args[i], now)
	}
	resolveRecordArgs(cmd, args, now)
}

// listOfDates reports whether a flag's help describes a comma-separated list of dates.
func listOfDates(usage string) bool { return strings.Contains(usage, isoDateText+",") }

// resolveRecordArgs handles a positional token that packs fields with colons
// (dest:depart:return:...): the fields whose names are dates are resolved, the
// others stay as typed. A variadic token applies to every argument from its slot.
func resolveRecordArgs(cmd *cobra.Command, args []string, now time.Time) {
	for slot, a := range usageArgsOf(cmd) {
		if !strings.Contains(a.Token, ":") {
			continue
		}
		names := strings.Split(a.Token, ":")
		for j := slot; j < len(args); j++ {
			fields := strings.Split(args[j], ":")
			for k, name := range names {
				if k < len(fields) && isDateToken(name) {
					fields[k] = models.ResolveDate(fields[k], now)
				}
			}
			args[j] = strings.Join(fields, ":")
			if !a.Variadic {
				break
			}
		}
	}
}

// usageArg is one positional argument named in a usage line.
type usageArg struct {
	Token    string
	Date     bool // the token names a date
	Optional bool // written in brackets
	Variadic bool // written with a trailing ...
}

// usageArgs is usageArgsWith with no flag knowledge: every unbracketed flag in
// the line is assumed to take a value.
func usageArgs(use string) []usageArg { return usageArgsWith(use, nil) }

// usageArgsOf reads the usage line with the command's own flag definitions, so
// a boolean flag written in the line does not swallow the word after it.
func usageArgsOf(cmd *cobra.Command) []usageArg {
	return usageArgsWith(cmd.Use, func(name string) bool {
		f := cmd.Flag(name)
		return f != nil && f.NoOptDefVal != ""
	})
}

// usageArgsWith lists the positional arguments of a usage line, in order. The
// command name, flags written in the line (with their values) and the generic
// [flags] and [options] placeholders are skipped. takesNoValue says whether the
// named flag is a switch; nil means unknown.
func usageArgsWith(use string, takesNoValue func(name string) bool) []usageArg {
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
			// A flag. Its value is the next token, unless written --flag=value, the
			// whole flag is bracketed on its own, or the flag is a switch.
			name := strings.TrimLeft(bare, "-")
			isSwitch := takesNoValue != nil && takesNoValue(name)
			skipValue = !strings.Contains(bare, "=") && !strings.HasSuffix(tok, "]") && !isSwitch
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

// dateSlots returns the indexes of the n actual arguments that can be the date
// arguments the usage line names. With fewer arguments than the line names, the
// missing ones are optional; which ones is not always decidable ([ORIGIN]
// DESTINATION [DATE] with two arguments), so every possible assignment counts.
// An argument is only rewritten when it is exactly today or tomorrow, which
// never is a place, so the union is safe. Only single-token optional arguments
// are understood ([ORIGIN]); TestDateInputsCarryTheMarker fails for a usage line
// with a date next to a variadic argument or a multi-token bracket group, so an
// unsupported shape cannot slip in unnoticed.
func dateSlots(cmd *cobra.Command, n int) []int {
	if layout, ok := cmd.Annotations[dateLayoutAnnotation]; ok {
		return layoutSlots(layout, n)
	}
	toks := usageArgsOf(cmd)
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

// layoutSlots reads a dateLayoutAnnotation value ("3:2" or "2:1;3:2") and
// returns the date index for n arguments, or nothing when n is not listed.
func layoutSlots(layout string, n int) []int {
	for _, pair := range strings.Split(layout, ";") {
		count, idx, ok := strings.Cut(pair, ":")
		if !ok {
			continue
		}
		c, err1 := strconv.Atoi(strings.TrimSpace(count))
		i, err2 := strconv.Atoi(strings.TrimSpace(idx))
		if err1 == nil && err2 == nil && c == n && i >= 0 && i < n {
			return []int{i}
		}
	}
	return nil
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
