// Command trvl-readout prints the weekly readout of MIK-10352 from the usage
// reports of the trvl heartbeat receiver: the useful-result rate, the
// capability mix and the return use over a window of seven UTC days.
//
// It only reads. Its input is the reference receiver's NDJSON file or the
// Analytics Engine dataset of the production Worker; it prints counts and
// never an install id.
package main

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	capabilities "github.com/MikkoParkkola/telemetry/capabilities"
)

// Row is one stored usage report.
type Row struct {
	Install string
	Day     string
	Nonce   string
	Usage   string
}

// Entry is one capability of a usage string.
type Entry struct {
	Capability string
	Calls      int
	Empty      int
	Errors     int
}

// Count is the calls, empty results and errors of one capability.
type Count struct {
	Calls  int
	Empty  int
	Errors int
}

// MixRow is a capability's share of all calls.
type MixRow struct {
	Name  string
	Calls int
	Share float64
}

// Result is the readout of one window.
type Result struct {
	Start, End    string
	Days          int
	BadRows       int
	Entries       int
	Installs      int
	ActiveTwoPlus int
	PerCapability map[string]Count
	Mix           []MixRow
	SearchNames   []string
	SearchCalls   int
	SearchUseful  int
}

// WindowError says why a window cannot be read.
type WindowError struct {
	Days   int
	Have   int
	Reason string
}

func (e *WindowError) Error() string {
	if e.Reason != "" {
		return e.Reason
	}
	return fmt.Sprintf("only %d of %d days have reports; wait for the next %d-day window", e.Have, e.Days, e.Days)
}

// maxCount is the largest count the receivers accept.
const maxCount = 99999

func number(s string) (int, bool) {
	// Canonical decimal: digits only, no leading zero, as the receivers read it.
	if s == "" || len(s) > 5 || (len(s) > 1 && s[0] == '0') {
		return 0, false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return 0, false
		}
	}
	n, err := strconv.Atoi(s)
	return n, err == nil && n <= maxCount
}

// ParseUsage reads `capability:calls:empty:errors,...` by the rules the
// receivers apply: names approved for some reporting project, each once,
// calls at least 1, empty plus errors no more than calls, every count at
// most 99999.
func ParseUsage(usage string) ([]Entry, bool) {
	if usage == "" {
		return nil, false
	}
	seen := map[string]bool{}
	var entries []Entry
	for _, part := range strings.Split(usage, ",") {
		f := strings.Split(part, ":")
		if len(f) != 4 || !capabilities.AnyProjectCapability(f[0]) || seen[f[0]] {
			return nil, false
		}
		calls, ok1 := number(f[1])
		empty, ok2 := number(f[2])
		errs, ok3 := number(f[3])
		if !ok1 || !ok2 || !ok3 || calls < 1 || empty+errs > calls {
			return nil, false
		}
		seen[f[0]] = true
		entries = append(entries, Entry{f[0], calls, empty, errs})
	}
	return entries, true
}

// better reports whether a beats b by the dedupe rule: most calls, then most
// empty, then most errors. The three numbers of the winner stay together.
func better(a, b Entry) bool {
	if a.Calls != b.Calls {
		return a.Calls > b.Calls
	}
	if a.Empty != b.Empty {
		return a.Empty > b.Empty
	}
	return a.Errors > b.Errors
}

type key struct{ install, day, nonce, capability string }

// Compute reads the window of `days` UTC days ending on `endDay`; `today` is
// the day of the run, which a window may not contain.
func Compute(rows []Row, endDay string, days int, today string) (Result, error) {
	end, err := time.Parse(time.DateOnly, endDay)
	if err != nil || days < 1 {
		return Result{}, &WindowError{Days: days, Reason: fmt.Sprintf("bad window: end %q, %d days", endDay, days)}
	}
	if endDay >= today {
		return Result{}, &WindowError{Days: days, Reason: "the window may not contain today: its reports are still arriving"}
	}
	start := end.AddDate(0, 0, -(days - 1)).Format(time.DateOnly)
	res := Result{Start: start, End: endDay, Days: days, PerCapability: map[string]Count{}}
	best := map[key]Entry{}
	haveDay := map[string]bool{}
	installDays := map[string]map[string]bool{}
	for _, r := range rows {
		if r.Day < start || r.Day > endDay {
			continue
		}
		// Only a real UTC day counts: a damaged export cannot invent one.
		if d, err := time.Parse(time.DateOnly, r.Day); err != nil || d.Format(time.DateOnly) != r.Day {
			res.BadRows++
			continue
		}
		entries, ok := ParseUsage(r.Usage)
		if !ok {
			res.BadRows++
			continue
		}
		haveDay[r.Day] = true
		if installDays[r.Install] == nil {
			installDays[r.Install] = map[string]bool{}
		}
		installDays[r.Install][r.Day] = true
		for _, e := range entries {
			k := key{r.Install, r.Day, r.Nonce, e.Capability}
			if cur, seen := best[k]; !seen || better(e, cur) {
				best[k] = e
			}
		}
	}
	if len(haveDay) < days {
		return Result{}, &WindowError{Days: days, Have: len(haveDay)}
	}
	res.Entries = len(best)
	for _, e := range best {
		c := res.PerCapability[e.Capability]
		res.PerCapability[e.Capability] = Count{c.Calls + e.Calls, c.Empty + e.Empty, c.Errors + e.Errors}
	}
	res.Installs = len(installDays)
	for _, d := range installDays {
		if len(d) >= 2 {
			res.ActiveTwoPlus++
		}
	}
	total := 0
	for name, c := range res.PerCapability {
		total += c.Calls
		res.Mix = append(res.Mix, MixRow{Name: name, Calls: c.Calls})
		if strings.HasPrefix(name, "search_") {
			res.SearchNames = append(res.SearchNames, name)
			res.SearchCalls += c.Calls
			res.SearchUseful += c.Calls - c.Empty - c.Errors
		}
	}
	sort.Strings(res.SearchNames)
	sort.Slice(res.Mix, func(i, j int) bool {
		if res.Mix[i].Calls != res.Mix[j].Calls {
			return res.Mix[i].Calls > res.Mix[j].Calls
		}
		return res.Mix[i].Name < res.Mix[j].Name
	})
	for i := range res.Mix {
		res.Mix[i].Share = float64(res.Mix[i].Calls) / float64(total)
	}
	return res, nil
}
