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
	"sort"
	"strings"
)

type event struct {
	Action      string `json:"Action"`
	Package     string `json:"Package"`
	ImportPath  string `json:"ImportPath"`  // build-output events
	FailedBuild string `json:"FailedBuild"` // package fail caused by a build
	Test        string `json:"Test"`
	Output      string `json:"Output"`
}

type key struct{ pkg, test string }

type report struct {
	Failed  bool
	Title   string
	Summary string // step summary markdown
	Alert   string // alert issue body
}

func classify(r io.Reader, exitCode string) (report, error) {
	var (
		fails, skips     []key
		passes           int
		failedPkgs       = map[string]bool{}
		pkgsWithTestFail = map[string]bool{}
		out              = map[key][]string{}
		buildOut         = map[string][]string{}
	)
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 1024*1024), 16*1024*1024)
	for sc.Scan() {
		var ev event
		if json.Unmarshal(sc.Bytes(), &ev) != nil {
			continue
		}
		k := key{ev.Package, ev.Test}
		switch ev.Action {
		case "output":
			out[k] = append(out[k], ev.Output)
		case "build-output":
			// Compiler diagnostics arrive keyed by import path; a failing
			// package names the build that broke it in FailedBuild, which can
			// be a dependency rather than the package itself.
			buildOut[ev.ImportPath] = append(buildOut[ev.ImportPath], ev.Output)
		case "fail":
			if ev.Test != "" {
				fails = append(fails, k)
				pkgsWithTestFail[ev.Package] = true
			} else {
				failedPkgs[ev.Package] = true
				if ev.FailedBuild != "" {
					out[k] = append(append([]string(nil), buildOut[ev.FailedBuild]...), out[k]...)
				}
			}
		case "skip":
			if ev.Test != "" {
				skips = append(skips, k)
			}
		case "pass":
			if ev.Test != "" {
				passes++
			}
		}
	}
	if err := sc.Err(); err != nil {
		return report{}, err
	}

	// Package failures with no failing test are build errors or panics.
	var pkgOnly []string
	for p := range failedPkgs {
		if !pkgsWithTestFail[p] {
			pkgOnly = append(pkgOnly, p)
		}
	}
	sort.Strings(pkgOnly)
	for _, p := range pkgOnly {
		fails = append(fails, key{p, ""})
	}

	// Report only leaf failures: a parent test fails whenever a subtest does.
	var leaf []key
	for _, f := range fails {
		isParent := false
		if f.test != "" {
			for _, g := range fails {
				if g.pkg == f.pkg && g.test != "" && strings.HasPrefix(g.test, f.test+"/") {
					isParent = true
					break
				}
			}
		}
		if !isParent {
			leaf = append(leaf, f)
		}
	}
	if exitCode == "" {
		exitCode = "0"
	}
	if exitCode != "0" && len(leaf) == 0 {
		leaf = []key{{"(unknown)", "go test exited " + exitCode + " without a parsed failure"}}
	}

	var throttled []key
	for _, s := range skips {
		for _, l := range out[s] {
			if strings.Contains(l, "transient provider noise") || strings.Contains(l, "throttled") {
				throttled = append(throttled, s)
				break
			}
		}
	}

	short := func(p string) string { return p[strings.LastIndex(p, "/")+1:] }
	provSet := map[string]bool{}
	for _, l := range leaf {
		provSet[short(l.pkg)] = true
	}
	providers := sortedKeys(provSet)

	lines := []string{"## Live probe results", "",
		fmt.Sprintf("- passed: %d", passes),
		fmt.Sprintf("- skipped: %d (throttled/transient: %d)", len(skips), len(throttled)),
		fmt.Sprintf("- failed: %d", len(leaf)), ""}
	var body []string
	for _, l := range leaf {
		tail := strings.TrimSpace(strings.Join(lastN(out[l], 15), ""))
		if r := []rune(tail); len(r) > 1500 { // characters, not bytes
			tail = string(r[len(r)-1500:])
		}
		name := l.test
		if name == "" {
			name = "(package build/panic)"
		}
		body = append(body, fmt.Sprintf("### `%s` %s", short(l.pkg), name), "", "```", tail, "```", "")
	}
	if len(throttled) > 0 {
		var names []string
		for i, s := range throttled {
			if i == 20 {
				break
			}
			names = append(names, fmt.Sprintf("`%s.%s`", short(s.pkg), s.test))
		}
		body = append(body, "Throttled/transient skips (not failures): "+strings.Join(names, ", "), "")
	}

	testSet := map[string]bool{}
	for _, l := range leaf {
		if l.test != "" {
			testSet[strings.SplitN(l.test, "/", 2)[0]] = true
		}
	}
	tests := sortedKeys(testSet)
	title := "Live probe failure: " + strings.Join(providers, ", ")
	if len(tests) > 0 {
		shown := tests
		more := ""
		if len(shown) > 4 {
			shown, more = shown[:4], ", ..."
		}
		title += " (" + strings.Join(shown, ", ") + more + ")"
	}
	if len(title) > 240 {
		title = title[:240]
	}
	return report{
		Failed:  len(leaf) > 0,
		Title:   title,
		Summary: strings.Join(append(lines, body...), "\n") + "\n",
		Alert:   strings.Join(body, "\n"),
	}, nil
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
	if err := os.WriteFile("alert_body.md", []byte(rep.Alert), 0o600); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
