// Command classify-probes reads the nightly live-probe `go test -json` output
// and decides whether the night failed. Throttled and transient skips are not
// failures; only leaf test failures, package build/panic failures, and a
// non-zero exit with nothing parsed are (#737, moved from inline Python in
// .github/workflows/live-probes.yml so it runs against fixtures offline).
//
// Usage: EXIT_CODE=<go test exit> go run ./scripts/ci/classify-probes [probes.json]
//
// Writes the step summary to $GITHUB_STEP_SUMMARY, the issue body to
// alert_body.md, and failed=/title= to $GITHUB_OUTPUT.
package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"

	"github.com/MikkoParkkola/trvl/internal/testutil"
)

type event struct {
	Time        string  `json:"Time"`
	Action      string  `json:"Action"`
	Package     string  `json:"Package"`
	ImportPath  string  `json:"ImportPath"`  // build-output events
	FailedBuild string  `json:"FailedBuild"` // package fail caused by a build
	Test        string  `json:"Test"`
	Elapsed     float64 `json:"Elapsed"`
	Output      string  `json:"Output"`
}

type key struct{ pkg, test string }

type report struct {
	Failed  bool
	Title   string
	Summary string // step summary markdown
	Alert   string // alert issue body
	Lines   string // one PASS/FAIL/SKIP line per top-level probe
	Nights  string // "blocked <probe><TAB><category>" / "passed <probe>" lines for the probe-blind counter
	Trace   string // allowlisted per-test events, one JSON object per line (run artifact)
}

func classify(r io.Reader, exitCode string) (report, error) {
	run, err := readEvents(r)
	if err != nil {
		return report{}, err
	}
	leaf := run.leafFailures(exitCode)
	throttled := run.throttledSkips()
	return render(run, leaf, throttled), nil
}

// probeRun is everything classify needs from one `go test -json` stream.
type probeRun struct {
	fails, skips []key
	passes       int
	passed       []key
	status       map[key]string      // every test's outcome: pass, skip or fail
	brokenPkgs   map[string]bool     // packages that failed as a whole
	testFailPkgs map[string]bool     // packages with at least one failing test
	running      map[key]bool        // tests under way: started, not paused, not ended
	logs         map[key][]string    // output lines per test (or package)
	buildLogs    map[string][]string // compiler output per import path
	trace        []string            // allowlisted events, one JSON object each
}

func readEvents(r io.Reader) (*probeRun, error) {
	run := &probeRun{
		brokenPkgs:   map[string]bool{},
		status:       map[key]string{},
		testFailPkgs: map[string]bool{},
		running:      map[key]bool{},
		logs:         map[key][]string{},
		buildLogs:    map[string][]string{},
	}
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 1024*1024), 16*1024*1024)
	for sc.Scan() {
		var ev event
		if json.Unmarshal(sc.Bytes(), &ev) == nil {
			run.add(ev)
		}
	}
	return run, sc.Err()
}

func (run *probeRun) add(ev event) {
	run.addTrace(ev)
	k := key{ev.Package, ev.Test}
	switch ev.Action {
	case "run", "cont":
		run.running[k] = true
	case "pass", "fail", "skip", "pause":
		delete(run.running, k)
	}
	switch ev.Action {
	case "output":
		run.logs[k] = append(run.logs[k], ev.Output)
	case "build-output":
		// Compiler output is keyed by import path. A failed package names the
		// build that broke it in FailedBuild, possibly a dependency.
		run.buildLogs[ev.ImportPath] = append(run.buildLogs[ev.ImportPath], ev.Output)
	case "fail":
		run.addFail(ev, k)
	case "skip":
		if ev.Test != "" {
			run.skips = append(run.skips, k)
			run.status[k] = "skip"
		}
	case "pass":
		if ev.Test != "" {
			run.passes++
			run.passed = append(run.passed, k)
			run.status[k] = "pass"
		}
	}
}

func (run *probeRun) addFail(ev event, k key) {
	if ev.Test != "" {
		run.fails = append(run.fails, k)
		run.status[k] = "fail"
		run.testFailPkgs[ev.Package] = true
		return
	}
	run.brokenPkgs[ev.Package] = true
	run.failRunning(ev.Package)
	if ev.FailedBuild != "" {
		run.logs[k] = append(append([]string(nil), run.buildLogs[ev.FailedBuild]...), run.logs[k]...)
	}
}

// failRunning marks the tests a failed package left unfinished as failed. A
// crash outside a test's own goroutine ends the package before the test's fail
// event. Go may attach the crash text to the package or to a parent test, so a
// test whose own output lacks it gets a copy.
func (run *probeRun) failRunning(pkg string) {
	var crash []string
	for k, logs := range run.logs {
		if i := crashStart(logs); k.pkg == pkg && i >= 0 {
			crash = logs[i:]
		}
	}
	for k := range run.running {
		if k.pkg != pkg {
			continue
		}
		if crashStart(run.logs[k]) < 0 {
			run.logs[k] = append(run.logs[k], crash...)
		}
		run.fails = append(run.fails, k)
		run.status[k] = "fail"
		run.testFailPkgs[pkg] = true
		delete(run.running, k)
	}
	slices.SortFunc(run.fails, func(a, b key) int { return strings.Compare(a.pkg+a.test, b.pkg+b.test) })
}

// crashStart is the index of the line a Go crash report starts with, or -1.
func crashStart(logs []string) int {
	return slices.IndexFunc(logs, func(s string) bool {
		return strings.HasPrefix(s, "panic: ") || strings.HasPrefix(s, "fatal error: ")
	})
}

// leafFailures lists what actually failed: failing tests without failing
// subtests, plus packages that failed with no failing test (build errors and
// panics), plus a placeholder when go test exited non-zero with no parsed
// failure (passes and skips may still have been parsed). Whatever holds a crash
// report is always listed.
func (run *probeRun) leafFailures(exitCode string) []key {
	all := append([]key(nil), run.fails...)
	var broken []string
	for p := range run.brokenPkgs {
		if !run.testFailPkgs[p] || crashStart(run.logs[key{p, ""}]) >= 0 {
			broken = append(broken, p)
		}
	}
	sort.Strings(broken)
	for _, p := range broken {
		all = append(all, key{p, ""})
	}
	var leaf []key
	for _, f := range all {
		if !hasFailingSubtest(all, f) || crashStart(run.logs[f]) >= 0 {
			leaf = append(leaf, f)
		}
	}
	if exitCode == "" {
		exitCode = "0"
	}
	if exitCode != "0" && len(leaf) == 0 {
		leaf = []key{{"(unknown)", "go test exited " + exitCode + " without a parsed failure"}}
	}
	return leaf
}

// hasFailingSubtest: a parent test fails whenever one of its subtests does.
func hasFailingSubtest(all []key, f key) bool {
	if f.test == "" {
		return false
	}
	for _, g := range all {
		if g.pkg == f.pkg && g.test != "" && strings.HasPrefix(g.test, f.test+"/") {
			return true
		}
	}
	return false
}

// blockedCategories is the closed set of reasons a probe is blocked, strongest
// first. A probe with several skips takes the strongest; the probe-blind issue shows
// it, so five probes skipped by one Google refusal read as one cause.
var blockedCategories = []string{"google-refusal", "rate-limited", "incomplete", "transient", "throttled"}

func categoryRank(c string) int {
	for i, b := range blockedCategories {
		if b == c {
			return i
		}
	}
	return len(blockedCategories)
}

// blockedLine says whether one line of a skip's output marks the skip as blocked:
// exactly the three phrases the nightly has always used (provider noise, a throttle,
// an incomplete search).
func blockedLine(l string) bool {
	return strings.Contains(l, "transient provider noise") || strings.Contains(l, "throttled") ||
		strings.Contains(l, testutil.IncompleteSkipPhrase)
}

// rateLimitSpelling folds the usual spellings of a rate limit into one.
var rateLimitSpelling = strings.NewReplacer("rate limit", "rate-limit", "rate_limit", "rate-limit", "ratelimit", "rate-limit")

// goFraming says whether a line is go test's own framing ("=== RUN TestX", "--- SKIP:
// TestX", "PASS", "ok pkg"). It carries test NAMES, which can say "Google" or "Quota"
// without any provider having refused anything, so it never names a cause.
func goFraming(l string) bool {
	t := strings.TrimSpace(l)
	return strings.HasPrefix(t, "=== ") || strings.HasPrefix(t, "--- ") || t == "PASS" || t == "FAIL" ||
		strings.HasPrefix(t, "ok ") || strings.HasPrefix(t, "FAIL\t") || strings.HasPrefix(t, "PASS\t")
}

// lineCause names the cause one line of output points to, or "" when it points to
// none. It never names a cause the text does not state.
func lineCause(l string) string {
	if goFraming(l) {
		return ""
	}
	low := rateLimitSpelling.Replace(strings.ToLower(l))
	switch {
	case strings.Contains(low, "google flights blocked the request") || strings.Contains(low, "google flights not asked") ||
		strings.Contains(low, "google") && (strings.Contains(low, "refus") ||
			strings.Contains(low, "throttl") || strings.Contains(low, "quota") || strings.Contains(low, "cooldown")):
		return "google-refusal"
	case strings.Contains(low, "rate-limit"):
		return "rate-limited"
	case strings.Contains(l, testutil.IncompleteSkipPhrase):
		return "incomplete"
	case strings.Contains(l, "transient provider noise"):
		return "transient"
	case strings.Contains(l, "throttled"):
		return "throttled"
	}
	return ""
}

// skipCategory is the cause of one skip: the skip is blocked when any line of its
// output carries one of the three phrases, and its category is the strongest cause
// stated on ANY of its lines (a refusal on a line of its own still counts). The bool
// is false when the skip is not blocked.
func skipCategory(logs []string) (string, bool) {
	blocked := false
	best := ""
	for _, l := range logs {
		if blockedLine(l) {
			blocked = true
		}
		if c := lineCause(l); c != "" && (best == "" || categoryRank(c) < categoryRank(best)) {
			best = c
		}
	}
	if !blocked {
		return "", false
	}
	if best == "" {
		best = "throttled"
	}
	return best, true
}

// traceMarkers are the phrases whose presence in an output line is worth a record in
// the run artifact: where Google or a provider refused or throttled, and where a probe
// says why it skipped. The record carries the phrase, never the line around it. The
// Google Flights refusal phrases come first: the first match on a line is recorded,
// and a skip line also carries the generic skip phrase.
var traceMarkers = []string{"google flights blocked the request", "google flights not asked",
	"google_refused", "quota refusal", "throttled", "rate-limit", "rate limit",
	"rate_limit", "transient provider noise", testutil.IncompleteSkipPhrase, skipMarker}

type traceEvent struct {
	Time    string  `json:"time,omitempty"`
	Action  string  `json:"action"`
	Package string  `json:"package"`
	Test    string  `json:"test,omitempty"`
	Elapsed float64 `json:"elapsed,omitempty"`
	Marker  string  `json:"marker,omitempty"`
}

// addTrace keeps what the run artifact may hold, an allowlist: when each test started
// and how it ended (time, action, package, test, elapsed), and, for an output line
// that carries one of the marker phrases, the phrase itself and the time of the line.
// No text of the line is kept, so provider diagnostics never leave the run. The
// artifact shows the first refusal marker seen and the test Go attached it to (none
// for package-level output); it does not say which request drew it.
func (run *probeRun) addTrace(ev event) {
	out := traceEvent{Time: ev.Time, Action: ev.Action, Package: ev.Package, Test: ev.Test, Elapsed: ev.Elapsed}
	switch ev.Action {
	case "run", "pass", "fail", "skip":
		if ev.Test == "" {
			return
		}
	case "output":
		for _, m := range traceMarkers {
			if strings.Contains(ev.Output, m) {
				out.Marker = strings.TrimSpace(m)
				break
			}
		}
		if out.Marker == "" {
			return
		}
	default:
		return
	}
	if b, err := json.Marshal(out); err == nil {
		run.trace = append(run.trace, string(b))
	}
}

// traceText is the trace as JSON lines, or "" when nothing was kept.
func (run *probeRun) traceText() string {
	if len(run.trace) == 0 {
		return ""
	}
	return strings.Join(run.trace, "\n") + "\n"
}

// throttledSkips are skips whose output says the provider throttled us, or that
// the search was partial or blocked (the probes' shared incomplete-search wording).
func (run *probeRun) throttledSkips() []key {
	var out []key
	for _, s := range run.skips {
		if _, ok := skipCategory(run.logs[s]); ok {
			out = append(out, s)
		}
	}
	return out
}

func pkgBase(p string) string { return p[strings.LastIndex(p, "/")+1:] }

// nights is what the probe-blind counter reads: "blocked <probe><TAB><category>" for
// every top-level probe with a throttled, transient or incomplete-search skip under
// it (the category is the strongest of its skips), and "passed <probe>" for every
// top-level probe that ran and passed with none. Another skip reason, a failure or a
// parent whose every subtest skipped is in neither list.
func (run *probeRun) nights(throttled []key) string {
	name := func(k key) string { return pkgBase(k.pkg) + "." + strings.SplitN(k.test, "/", 2)[0] }
	failedTop := map[string]bool{}
	for _, k := range run.fails {
		failedTop[name(k)] = true
	}
	blocked := map[string]bool{}
	category := map[string]string{}
	for _, k := range throttled {
		n := name(k)
		if failedTop[n] {
			continue
		}
		blocked[n] = true
		if c, _ := skipCategory(run.logs[k]); c != "" && (category[n] == "" || categoryRank(c) < categoryRank(category[n])) {
			category[n] = c
		}
	}
	passed := map[string]bool{}
	for _, k := range run.passed {
		if k.test == "" || strings.Contains(k.test, "/") || blocked[name(k)] || failedTop[name(k)] {
			continue
		}
		if n, _ := run.allSubtestsSkipped(k); n == 0 {
			passed[name(k)] = true
		}
	}
	var lines []string
	for _, n := range sortedKeys(blocked) {
		lines = append(lines, "blocked "+n+"\t"+category[n])
	}
	for _, n := range sortedKeys(passed) {
		lines = append(lines, "passed "+n)
	}
	if len(lines) == 0 {
		return ""
	}
	return strings.Join(lines, "\n") + "\n"
}

// skipReasonLine matches a t.Skip message in go test output: "file.go:N: text".
var skipReasonLine = regexp.MustCompile(`^\s*\S+\.go:\d+: (.*)$`)

// probeLines is one PASS, FAIL or SKIP line per top-level probe, sorted. A skip
// carries its reason (the last t.Skip message in its output), so a probe that
// skipped itself cannot be read as one that passed. Subtests stay out: the
// flights probes have hundreds.
func (run *probeRun) probeLines() []string {
	type row struct {
		k      key
		status string
	}
	var rows []row
	for _, group := range []struct {
		status string
		keys   []key
	}{{"PASS", run.passed}, {"FAIL", run.fails}, {"SKIP", run.skips}} {
		for _, k := range group.keys {
			if k.test != "" && !strings.Contains(k.test, "/") {
				rows = append(rows, row{k, group.status})
			}
		}
	}
	sort.Slice(rows, func(i, j int) bool {
		if rows[i].k.pkg != rows[j].k.pkg {
			return rows[i].k.pkg < rows[j].k.pkg
		}
		return rows[i].k.test < rows[j].k.test
	})
	lines := make([]string, 0, len(rows))
	for _, r := range rows {
		status, detail := r.status, ""
		switch status {
		case "SKIP":
			detail = skipReason(run.logs[r.k])
		case "PASS":
			// A parent whose every subtest skipped ran nothing: report it as a skip.
			if n, why := run.allSubtestsSkipped(r.k); n > 0 {
				status, detail = "SKIP", fmt.Sprintf("all %d subtests skipped: %s", n, why)
			}
		}
		line := status + " " + pkgBase(r.k.pkg) + "." + r.k.test
		if detail != "" {
			line += ": " + detail
		}
		lines = append(lines, escapeControls(line))
	}
	return lines
}

// allSubtestsSkipped counts the leaf subtests under parent when every one of
// them skipped, with the first one's reason; it returns 0 when the parent has no
// subtests or any leaf passed or failed.
func (run *probeRun) allSubtestsSkipped(parent key) (int, string) {
	prefix := parent.test + "/"
	var leaves []key
	for k := range run.status {
		if k.pkg != parent.pkg || !strings.HasPrefix(k.test, prefix) {
			continue
		}
		isLeaf := true
		for other := range run.status {
			if other.pkg == k.pkg && strings.HasPrefix(other.test, k.test+"/") {
				isLeaf = false
				break
			}
		}
		if isLeaf {
			leaves = append(leaves, k)
		}
	}
	if len(leaves) == 0 {
		return 0, ""
	}
	sort.Slice(leaves, func(i, j int) bool { return leaves[i].test < leaves[j].test })
	for _, l := range leaves {
		if run.status[l] != "skip" {
			return 0, ""
		}
	}
	return len(leaves), skipReason(run.logs[leaves[0]])
}

// skipMarker prefixes the skip message of a probe whose reason must reach the
// log exactly: a cleanup that logs after t.Skip would otherwise become the last
// diagnostic line. A marked line wins; unmarked skips fall back to the last line.
const skipMarker = "skip reason: "

func skipReason(logs []string) string {
	for i := len(logs) - 1; i >= 0; i-- {
		line := strings.TrimRight(logs[i], "\r\n")
		if at := strings.Index(line, skipMarker); at >= 0 {
			return strings.TrimSpace(line[at+len(skipMarker):])
		}
	}
	// No marker: the last diagnostic line is a guess (it may be a cleanup log, not
	// the reason), so the line says so.
	if last := lastSkipReason(logs); last != "" {
		return "[unmarked] " + last
	}
	return ""
}

// escapeControls writes control characters as \xNN: skip reasons are provider
// text and must not carry carriage returns or terminal escapes into the log.
func escapeControls(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r < 0x20 || r == 0x7f {
			fmt.Fprintf(&b, `\x%02x`, r)
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

// failureLog is the alert text for the job log, with provider text kept from
// giving the runner a command: "| " stops a line starting with "::", and the
// older "##[" form, which counts anywhere in a line, is broken up.
func failureLog(alert string) string {
	lines := strings.Split(strings.TrimSpace(alert), "\n")
	for i, l := range lines {
		lines[i] = "| " + strings.ReplaceAll(escapeControls(l), "##[", "# #[")
	}
	return strings.Join(lines, "\n")
}

func lastSkipReason(logs []string) string {
	for i := len(logs) - 1; i >= 0; i-- {
		if m := skipReasonLine.FindStringSubmatch(strings.TrimRight(logs[i], "\r\n")); m != nil {
			return strings.TrimSpace(m[1])
		}
	}
	return ""
}

func render(run *probeRun, leaf, throttled []key) report {
	probeLines := run.probeLines()
	head := []string{"## Live probe results", "",
		fmt.Sprintf("- passed: %d", run.passes),
		fmt.Sprintf("- skipped: %d (throttled/transient: %d)", len(run.skips), len(throttled)),
		fmt.Sprintf("- failed: %d", len(leaf)), ""}
	if len(probeLines) > 0 {
		head = append(head, "### Per probe", "", "```", defuseFences(strings.Join(probeLines, "\n")), "```", "")
	}
	var body []string
	for _, l := range leaf {
		body = append(body, failureSection(l, run.logs[l])...)
	}
	if len(throttled) > 0 {
		var names []string
		for i, s := range throttled {
			if i == 20 {
				break
			}
			names = append(names, fmt.Sprintf("`%s.%s`", pkgBase(s.pkg), s.test))
		}
		body = append(body, "Throttled/transient skips (not failures): "+strings.Join(names, ", "), "")
	}
	return report{
		Failed:  len(leaf) > 0,
		Title:   alertTitle(leaf),
		Summary: strings.Join(append(head, body...), "\n") + "\n",
		Alert:   strings.Join(body, "\n"),
		Lines:   strings.Join(probeLines, "\n"),
		Nights:  run.nights(throttled),
		Trace:   run.traceText(),
	}
}

// failureSection is one failure's heading and the end of its output, or the
// start of a crash, whose cause comes before a long stack. Capped at 15 lines
// and 1500 characters (not bytes).
func failureSection(l key, logs []string) []string {
	crash := crashStart(logs)
	var tail string
	if crash >= 0 {
		tail = strings.TrimSpace(strings.Join(logs[crash:min(crash+15, len(logs))], ""))
		if r := []rune(tail); len(r) > 1500 {
			tail = string(r[:1500])
		}
	} else {
		tail = strings.TrimSpace(strings.Join(lastN(logs, 15), ""))
		if r := []rune(tail); len(r) > 1500 {
			tail = string(r[len(r)-1500:])
		}
	}
	name := l.test
	if name == "" {
		name = "(package build/panic)"
	}
	tail = defuseFences(tail)
	return []string{fmt.Sprintf("### `%s` %s", pkgBase(l.pkg), name), "", "```", tail, "```", ""}
}

// fenceRun matches a backtick run long enough to open or close a code block.
var fenceRun = regexp.MustCompile("`{3,}")

// defuseFences turns each run of three or more backticks in provider output
// into apostrophes, so text quoted into a public issue cannot close its code
// block (threat review F2). A longer fence would not do: GitHub ignores fences
// past 255 backticks. Shorter runs, which cannot end a block, stay as they are.
func defuseFences(s string) string {
	return fenceRun.ReplaceAllStringFunc(s, func(run string) string { return strings.Repeat("'", len(run)) })
}

// alertTitle names the failing providers and up to four top-level tests,
// capped at 240 bytes.
func alertTitle(leaf []key) string {
	provs, tests := map[string]bool{}, map[string]bool{}
	for _, l := range leaf {
		provs[pkgBase(l.pkg)] = true
		if l.test != "" {
			tests[strings.SplitN(l.test, "/", 2)[0]] = true
		}
	}
	title := "Live probe failure: " + strings.Join(sortedKeys(provs), ", ")
	if names := sortedKeys(tests); len(names) > 0 {
		more := ""
		if len(names) > 4 {
			names, more = names[:4], ", ..."
		}
		title += " (" + strings.Join(names, ", ") + more + ")"
	}
	if len(title) > 240 {
		title = title[:240]
	}
	return title
}

func lastN(s []string, n int) []string {
	if len(s) > n {
		return s[len(s)-n:]
	}
	return s
}

func sortedKeys(m map[string]bool) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// writeNights leaves the probe-blind counter its input next to the other outputs.
func writeNights(text string) error {
	return os.WriteFile("probe-nights.txt", []byte(text), 0o600)
}

func appendFile(path, text string) error {
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600) // #nosec G304 -- path is $GITHUB_STEP_SUMMARY or $GITHUB_OUTPUT, set by the Actions runner.
	if err != nil {
		return err
	}
	if _, err := f.WriteString(text); err != nil {
		_ = f.Close()
		return err
	}
	return f.Close()
}

func main() {
	path := "probes.json"
	if len(os.Args) > 1 {
		path = os.Args[1]
	}
	f, err := os.Open(filepath.Clean(path)) // #nosec G304 G703 -- the CI step names its own go test -json output file here; reading that file is this tool's job.
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	rep, err := classify(f, os.Getenv("EXIT_CODE"))
	_ = f.Close()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	failed := "false"
	if rep.Failed {
		failed = "true"
	}
	if rep.Lines != "" {
		fmt.Println(rep.Lines) // the job log shows each probe's result, skips with their reason
	}
	if rep.Failed {
		fmt.Println(failureLog(rep.Alert)) // a manual run opens no issue, so its reasons are only here
	}
	for _, w := range []struct{ path, text string }{
		{os.Getenv("GITHUB_STEP_SUMMARY"), rep.Summary},
		{os.Getenv("GITHUB_OUTPUT"), "failed=" + failed + "\ntitle=" + rep.Title + "\n"},
	} {
		if w.path == "" {
			continue
		}
		if err := appendFile(w.path, w.text); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
	}
	if err := writeNights(rep.Nights); err != nil {
		// The counter is a side report: its input missing must not fail the night.
		fmt.Println("::warning::probe-blind: could not write probe-nights.txt:", err)
	}
	if err := os.WriteFile("probe-trace.jsonl", []byte(rep.Trace), 0o600); err != nil {
		// The run artifact is a side report too.
		fmt.Println("::warning::probe-blind: could not write probe-trace.jsonl:", err)
	}
	if err := os.WriteFile("alert_body.md", []byte(rep.Alert), 0o600); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
