package faretruth

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCheapestKeepsTheLowestFareOfEachDay(t *testing.T) {
	dir := t.TempDir()
	write := func(name, rows string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(rows), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("2022-05-01.csv", "ATL,BOS,2022-05-03,0,-1,9000,UA\nATL,BOS,2022-05-03,0,-1,7000,DL\nBOS,ATL,2022-05-04,0,-1,5000,UA\n")
	write("2022-05-03.csv", "ATL,BOS,2022-05-05,0,-1,8000,UA\n")

	var csv strings.Builder
	if err := WriteCheapest(&csv, dir); err != nil {
		t.Fatal(err)
	}
	want := "2022-05-01,ATL,BOS,2022-05-03,7000\n2022-05-01,BOS,ATL,2022-05-04,5000\n2022-05-03,ATL,BOS,2022-05-05,8000\n"
	if csv.String() != want {
		t.Errorf("table:\n%swant:\n%s", csv.String(), want)
	}

	table, err := ReadCheapest(strings.NewReader(want))
	if err != nil {
		t.Fatal(err)
	}
	if got := len(table.days); got != 2 {
		t.Fatalf("%d search days, want 2: a day without a search is not a day", got)
	}
	out, back := table.route("ATL", "BOS"), table.route("BOS", "ATL")
	for _, c := range []struct {
		day, route, lead int
		want             int32
	}{{0, out, 2, 7000}, {0, back, 3, 5000}, {0, out, 3, none}, {2, out, 2, 8000}, {2, back, 1, none}} {
		if got := table.fare(c.day, option{c.route, c.lead}); got != c.want {
			t.Errorf("day %d route %d lead %d: %d, want %d", c.day, c.route, c.lead, got, c.want)
		}
	}
}

func TestReadCheapestRefusesBadLines(t *testing.T) {
	good := "2022-05-01,ATL,BOS,2022-05-03,7000\n"
	if _, err := ReadCheapest(strings.NewReader(good)); err != nil {
		t.Fatalf("a good line: %v", err)
	}
	for name, bad := range map[string]string{
		"empty":                   "",
		"no fare":                 "2022-05-01,ATL,BOS,2022-05-03,0\n",
		"fare not a number":       "2022-05-01,ATL,BOS,2022-05-03,cheap\n",
		"fare too large":          "2022-05-01,ATL,BOS,2022-05-03,99999999999\n",
		"bad search day":          "2022-05-32,ATL,BOS,2022-05-03,7000\n",
		"travel before search":    "2022-05-01,ATL,BOS,2022-04-30,7000\n",
		"search days in disorder": good + "2022-04-01,ATL,BOS,2022-05-03,7000\n",
		"missing column":          "2022-05-01,ATL,BOS,2022-05-03\n",
	} {
		if _, err := ReadCheapest(strings.NewReader(bad)); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}
