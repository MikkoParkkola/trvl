package main

import (
	"os"
	"strings"
	"testing"
)

func classifyFixture(t *testing.T, name, exitCode string) report {
	t.Helper()
	f, err := os.Open("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	rep, err := classify(f, exitCode)
	if err != nil {
		t.Fatal(err)
	}
	return rep
}

// A night where every Google call is throttled ends yellow: skips, no failure,
// no alert (#737).
func TestThrottledNightIsNotAFailure(t *testing.T) {
	rep := classifyFixture(t, "throttled_night.json", "0")
	if rep.Failed {
		t.Fatalf("failed = true, want false; title %q", rep.Title)
	}
	if !strings.Contains(rep.Summary, "- skipped: 3 (throttled/transient: 3)") || !strings.Contains(rep.Summary, "- failed: 0") {
		t.Errorf("summary = %q", rep.Summary)
	}
}

// Only the failing subtest is reported, not its parent.
func TestLeafFailureReportedOnce(t *testing.T) {
	rep := classifyFixture(t, "leaf_failure.json", "1")
	if !rep.Failed || rep.Title != "Live probe failure: flights (TestBagsProbe)" {
		t.Fatalf("failed=%v title=%q", rep.Failed, rep.Title)
	}
	if strings.Count(rep.Alert, "### ") != 1 || !strings.Contains(rep.Alert, "TestBagsProbe/[1,0]_carryon") ||
		!strings.Contains(rep.Alert, "unexpected flight data format") {
		t.Errorf("alert = %q", rep.Alert)
	}
}

// A package that fails with no failing test (build error, panic) is reported.
func TestPackagePanicReported(t *testing.T) {
	rep := classifyFixture(t, "package_panic.json", "1")
	if !rep.Failed || rep.Title != "Live probe failure: ground" {
		t.Fatalf("failed=%v title=%q", rep.Failed, rep.Title)
	}
	if !strings.Contains(rep.Alert, "(package build/panic)") || !strings.Contains(rep.Alert, "index out of range") {
		t.Errorf("alert = %q", rep.Alert)
	}
}

// A build failure reports the compiler diagnostic, which go test -json sends
// as build-output events keyed by import path.
func TestBuildFailureShowsCompilerOutput(t *testing.T) {
	rep := classifyFixture(t, "build_failure.json", "1")
	if !rep.Failed || rep.Title != "Live probe failure: ground" {
		t.Fatalf("failed=%v title=%q", rep.Failed, rep.Title)
	}
	if !strings.Contains(rep.Alert, "undefined: oebbZone") {
		t.Errorf("alert = %q, want the compiler diagnostic", rep.Alert)
	}
	// A dependency that fails to compile is named by FailedBuild.
	rep = classifyFixture(t, "dependency_build_failure.json", "1")
	if !rep.Failed || !strings.Contains(rep.Alert, "undefined: canonTimeKeyX") {
		t.Errorf("dependency build failure: failed=%v alert=%q", rep.Failed, rep.Alert)
	}
}

// The alert tail is cut on a character boundary.
func TestAlertTailKeepsCharacters(t *testing.T) {
	line := `{"Action":"output","Package":"p/q","Test":"TestProbeX","Output":"` + strings.Repeat("ä", 1600) + `\n"}` + "\n" +
		`{"Action":"fail","Package":"p/q","Test":"TestProbeX"}` + "\n"
	rep, err := classify(strings.NewReader(line), "1")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(rep.Alert, strings.Repeat("ä", 1500)) || strings.ContainsRune(rep.Alert, '�') {
		t.Error("alert tail split a character or lost the last 1500")
	}
}

// A non-zero exit with no parsed failure still fails the night.
func TestUnparsedNonZeroExitFails(t *testing.T) {
	rep := classifyFixture(t, "unparsed_exit.json", "2")
	if !rep.Failed || !strings.Contains(rep.Alert, "go test exited 2 without a parsed failure") {
		t.Fatalf("failed=%v alert=%q", rep.Failed, rep.Alert)
	}
	if rep := classifyFixture(t, "unparsed_exit.json", "0"); rep.Failed {
		t.Fatal("exit 0 with only passes reported as failed")
	}
}

// Every top-level probe gets one line in the job log and the step summary, and a
// skip carries its reason, so a skipped probe cannot pass for a passing one.
func TestPerProbeLinesNameResultAndSkipReason(t *testing.T) {
	rep := classifyFixture(t, "skip_with_reason.json", "0")
	for _, want := range []string{
		"SKIP ground.TestLiveProbe_OebbShopClientSignature: [unmarked] SKIPPED, NOT PASSED: the shop answered every arm with its 403 block page.",
		"PASS ground.TestLiveProbe_OebbStationIDs",
	} {
		if !strings.Contains(rep.Lines, want) {
			t.Errorf("lines missing %q:\n%s", want, rep.Lines)
		}
		if !strings.Contains(rep.Summary, want) {
			t.Errorf("step summary missing %q", want)
		}
	}
	if fail := classifyFixture(t, "leaf_failure.json", "1"); !strings.Contains(fail.Lines, "FAIL flights.TestBagsProbe") {
		t.Errorf("failing probe has no FAIL line:\n%s", fail.Lines)
	}
	// Subtests stay out of the list: the flights probes have hundreds.
	if thr := classifyFixture(t, "throttled_night.json", "0"); strings.Contains(thr.Lines, "TestFiltersProbe/") {
		t.Errorf("subtest listed:\n%s", thr.Lines)
	}
}

// A parent whose every subtest skipped did not run anything: it is a SKIP with
// the children's reason, never a PASS. One passing child makes it a PASS.
func TestParentOfOnlySkippedSubtestsIsSkip(t *testing.T) {
	rep := classifyFixture(t, "parent_subtests_skipped.json", "0")
	if want := "SKIP p.TestAllChildrenSkipProbe: all 2 subtests skipped: [unmarked] child a reason"; !strings.Contains(rep.Lines, want) {
		t.Errorf("lines missing %q:\n%s", want, rep.Lines)
	}
	if want := "PASS p.TestSomeChildrenRunProbe"; !strings.Contains(rep.Lines, want) {
		t.Errorf("lines missing %q:\n%s", want, rep.Lines)
	}
}

// A marked "skip reason: " line is the reason even when a later cleanup line
// follows it, and control characters never reach the log or the summary.
func TestMarkedSkipReasonWinsAndControlCharsAreEscaped(t *testing.T) {
	rep := classifyFixture(t, "marked_skip.json", "0")
	if want := "SKIP p.TestMarkedSkipProbe: the real reason"; !strings.Contains(rep.Lines, want) {
		t.Errorf("lines missing %q:\n%s", want, rep.Lines)
	}
	for _, text := range []string{rep.Lines, rep.Summary} {
		for _, r := range strings.ReplaceAll(text, "\n", "") {
			if r < 0x20 || r == 0x7f {
				t.Errorf("control character %q reached the output:\n%q", r, text)
				break
			}
		}
	}
	if !strings.Contains(rep.Lines, `\x1b[31mno`) {
		t.Errorf("escaped reason missing:\n%q", rep.Lines)
	}
}

// A crash in a goroutine of the code under test ends the package while the test
// is still running, so no fail event names the test. The fixture is a captured
// go test -json stream: an earlier test failed, another is still queued, and a
// subtest of the crashing test was throttled.
func TestCrashDuringATestNamesItAndShowsTheCause(t *testing.T) {
	rep := classifyFixture(t, "crash_during_test.json", "1")
	if !rep.Failed || rep.Title != "Live probe failure: flights (TestEarlierProbe, TestFlightsProbe)" {
		t.Fatalf("failed=%v title=%q", rep.Failed, rep.Title)
	}
	if !strings.Contains(rep.Alert, "panic: test reached the live currency converter") {
		t.Errorf("alert = %q, want the crash text", rep.Alert)
	}
	if !strings.Contains(rep.Lines, "FAIL flights.TestFlightsProbe") {
		t.Errorf("lines = %q, want the crashed probe as FAIL", rep.Lines)
	}
	if strings.Contains(rep.Nights, "TestFlightsProbe") {
		t.Errorf("nights = %q, want the crashed probe in neither list", rep.Nights)
	}
}

// Go attaches crash text to the package when no single test is on top; the
// interrupted test still gets the cause.
func TestCrashTextOnThePackageReachesTheRunningTest(t *testing.T) {
	const stream = `{"Action":"run","Package":"x/flights","Test":"TestAProbe"}
{"Action":"output","Package":"x/flights","Output":"panic: boom\n"}
{"Action":"fail","Package":"x/flights"}`
	rep, err := classify(strings.NewReader(stream), "1")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(rep.Title, "TestAProbe") || !strings.Contains(rep.Alert, "panic: boom") {
		t.Errorf("title=%q alert=%q", rep.Title, rep.Alert)
	}
}

// A crash after an earlier failure, between tests or in a parent whose subtest
// failed, is still quoted.
func TestCrashAfterAnEarlierFailureIsStillShown(t *testing.T) {
	for name, stream := range map[string]string{
		"between tests": `{"Action":"run","Package":"x/flights","Test":"TestAProbe"}
{"Action":"fail","Package":"x/flights","Test":"TestAProbe"}
{"Action":"output","Package":"x/flights","Output":"panic: boom\n"}
{"Action":"fail","Package":"x/flights"}`,
		"in the parent": `{"Action":"run","Package":"x/flights","Test":"TestAProbe"}
{"Action":"run","Package":"x/flights","Test":"TestAProbe/one"}
{"Action":"fail","Package":"x/flights","Test":"TestAProbe/one"}
{"Action":"output","Package":"x/flights","Test":"TestAProbe","Output":"panic: boom\n"}
{"Action":"fail","Package":"x/flights"}`,
	} {
		rep, err := classify(strings.NewReader(stream), "1")
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(rep.Alert, "panic: boom") {
			t.Errorf("%s: alert = %q, want the crash text", name, rep.Alert)
		}
	}
}
