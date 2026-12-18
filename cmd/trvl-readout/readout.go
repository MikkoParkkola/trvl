// Command trvl-readout prints the weekly readout of MIK-10352 from the usage
// reports of the trvl heartbeat receiver: the useful-result rate, the
// capability mix and the return use over a window of seven UTC days.
//
// It only reads. Its input is the reference receiver's NDJSON file or the
// Analytics Engine dataset of the production Worker; it prints counts and
// never an install id.
package main

import "io"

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

func (e *WindowError) Error() string { return "" }

// ParseUsage reads `capability:calls:empty:errors,...`.
func ParseUsage(_ string) ([]Entry, bool) { return nil, false }

// Compute reads the window of `days` UTC days ending on `endDay`; `today` is
// the day of the run, which a window may not contain.
func Compute(_ []Row, _ string, _ int, _ string) (Result, error) {
	return Result{}, nil
}

// ReadNDJSON keeps the usage reports of project trvl from the reference
// receiver's file.
func ReadNDJSON(_ io.Reader) ([]Row, error) { return nil, nil }

func main() {}
