package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const aeRowsGood = `{"install":"i1","day":"2026-12-03","nonce":"aaaaaaaaaaaaaaaa","usage":"search_cars:2:0:0","si":1}
{"install":"i2","day":"2026-12-03","nonce":"bbbbbbbbbbbbbbbb","usage":"other:1:0:0","si":"1"}
`

func TestDecodeAEReadsRowsAndChecksTheDayCounts(t *testing.T) {
	rows, err := decodeAE([]byte(aeRowsGood), []byte(`{"day":"2026-12-03","n":2}`+"\n"))
	if err != nil || len(rows) != 2 || rows[0].Install != "i1" || rows[1].Usage != "other:1:0:0" {
		t.Fatalf("rows %v, err %v", rows, err)
	}
	if _, err := decodeAE([]byte(aeRowsGood), []byte(`{"day":"2026-12-03","n":3}`)); err == nil || !strings.Contains(err.Error(), "partial") {
		t.Errorf("a day with fewer rows than counted must be refused: %v", err)
	}
	sampled := `{"install":"i1","day":"2026-12-03","nonce":"aaaaaaaaaaaaaaaa","usage":"other:1:0:0","si":10}`
	if _, err := decodeAE([]byte(sampled), []byte(`{"day":"2026-12-03","n":1}`)); err == nil || !strings.Contains(err.Error(), "sample interval") {
		t.Errorf("sampled input must be refused: %v", err)
	}
	if _, err := decodeAE([]byte("not json"), nil); err == nil {
		t.Error("a non-JSON answer must be refused")
	}
	// An empty count answer, a day missing from the rows, a day counted twice
	// and a row with no sample interval are all refused.
	if _, err := decodeAE([]byte(aeRowsGood), nil); err == nil {
		t.Error("rows without any count must be refused")
	}
	if _, err := decodeAE(nil, []byte(`{"day":"2026-12-03","n":1}`)); err == nil {
		t.Error("a counted day with no rows must be refused")
	}
	twice := `{"day":"2026-12-03","n":2}` + "\n" + `{"day":"2026-12-03","n":2}`
	if _, err := decodeAE([]byte(aeRowsGood), []byte(twice)); err == nil {
		t.Error("a day counted twice must be refused")
	}
	noSample := `{"install":"i1","day":"2026-12-03","nonce":"aaaaaaaaaaaaaaaa","usage":"other:1:0:0"}`
	if _, err := decodeAE([]byte(noSample), []byte(`{"day":"2026-12-03","n":1}`)); err == nil {
		t.Error("a row with no sample interval must be refused")
	}
}

func TestWindowWideSamplingCheck(t *testing.T) {
	if err := decodeMaxSample([]byte(`{"m":1}`)); err != nil {
		t.Errorf("an unsampled dataset: %v", err)
	}
	for _, bad := range []string{``, `{"m":10}`, `{"m":null}`, `{}`} {
		if err := decodeMaxSample([]byte(bad)); err == nil {
			t.Errorf("%q must be refused", bad)
		}
	}
}

func TestRunPrintsCountsOnlyAndExitsThreeOnAShortWindow(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "usage.ndjson")
	line := `{"project":"trvl","event":"usage","install_id":"SECRETINSTALL","usage_day":"2026-12-03","usage_nonce":"aaaaaaaaaaaaaaaa","usage":"search_cars:2:1:0"}` + "\n"
	if err := os.WriteFile(file, []byte(line), 0o600); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)
	var out, errOut bytes.Buffer
	// Seven days wanted, one present: refused with exit 3.
	if code := run([]string{"-ndjson", file, "-end", "2026-12-03"}, &out, &errOut, now); code != 3 || !strings.Contains(errOut.String(), "only 1 of 7 days") {
		t.Fatalf("code %d, stderr %q", code, errOut.String())
	}
	if out.Len() != 0 {
		t.Errorf("a refused window prints no numbers: %q", out.String())
	}
	// No token and no file: a clear error, exit 1.
	t.Setenv("CLOUDFLARE_API_TOKEN", "")
	errOut.Reset()
	if code := run(nil, &out, &errOut, now); code != 1 || !strings.Contains(errOut.String(), "CLOUDFLARE_API_TOKEN") {
		t.Errorf("code %d, stderr %q", code, errOut.String())
	}
}

func TestPrintedReadoutNamesNoInstall(t *testing.T) {
	rows := []Row{{"SECRETINSTALL", "2026-12-03", "aaaaaaaaaaaaaaaa", "search_cars:2:1:0,other:3:0:0"}}
	res, err := Compute(rows, "2026-12-03", 1, "2026-12-04")
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	printReadout(&out, res)
	text := out.String()
	if strings.Contains(text, "SECRETINSTALL") || !strings.Contains(text, "1 of 2 calls (50.0%)") {
		t.Errorf("readout:\n%s", text)
	}
}

func TestRunReadsASevenDayFileAndChecksTheWindowFirst(t *testing.T) {
	var lines []string
	for _, d := range []string{"2026-11-27", "2026-11-28", "2026-11-29", "2026-11-30", "2026-12-01", "2026-12-02", "2026-12-03"} {
		lines = append(lines, `{"project":"trvl","event":"usage","install_id":"I1","usage_day":"`+d+`","usage_nonce":"aaaaaaaaaaaaaaaa","usage":"search_cars:2:0:0"}`)
	}
	lines = append(lines, `{"project":"trvl","event":"usage","install_id":"I1","usage_day":"2026-12-03","usage_nonce":"aaaaaaaaaaaaaaaa","usage":"search_cars:2:0:0"}`)
	file := filepath.Join(t.TempDir(), "usage.ndjson")
	if err := os.WriteFile(file, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)
	var out, errOut bytes.Buffer
	if code := run([]string{"-ndjson", file}, &out, &errOut, now); code != 0 {
		t.Fatalf("code %d, stderr %q", code, errOut.String())
	}
	// A resent report (the last line) must not count twice: 7 days x 2 calls.
	if !strings.Contains(out.String(), "14 of 14 calls (100.0%)") || !strings.Contains(out.String(), "on 2 or more of the days: 1 (100.0%)") {
		t.Errorf("readout:\n%s", out.String())
	}
	// The window is checked before any input is touched: today is exit 3, a
	// bad day is exit 1, whatever the credentials.
	t.Setenv("CLOUDFLARE_API_TOKEN", "")
	errOut.Reset()
	if code := run([]string{"-end", "2026-12-04"}, &out, &errOut, now); code != 3 {
		t.Errorf("an end of today must exit 3, got %d (%q)", code, errOut.String())
	}
	if code := run([]string{"-end", "2026-12-03x"}, &out, &errOut, now); code != 1 {
		t.Errorf("a bad day must exit 1, got %d", code)
	}
}
