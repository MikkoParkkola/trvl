package faretruth

import (
	"fmt"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const header = "legId,searchDate,flightDate,startingAirport,destinationAirport,totalFare,segmentsDepartureTimeEpochSeconds,segmentsArrivalTimeEpochSeconds,segmentsAirlineCode\n"

// roundTrip sends raw tickets through the slicer and reads the day back.
func roundTrip(t *testing.T, raw []Ticket) *Day {
	t.Helper()
	instant := func(v int64) string {
		if v == 0 {
			return ""
		}
		return fmt.Sprint(v)
	}
	var b strings.Builder
	b.WriteString(header)
	for i, k := range raw {
		fmt.Fprintf(&b, "%d,2022-06-01,%s,%s,%s,%d.%02d,%s,%s,UA\n", i, k.Date, k.From, k.To, k.Cents/100, k.Cents%100, instant(k.Dep), instant(k.Arr))
	}
	dir := t.TempDir()
	if _, err := Slice(strings.NewReader(b.String()), dir); err != nil {
		t.Fatal(err)
	}
	if len(raw) == 0 {
		return NewDay("2022-06-01", nil)
	}
	day, err := ReadDay(filepath.Join(dir, "2022-06-01.csv"))
	if err != nil {
		t.Fatal(err)
	}
	return day
}

func TestSlice_KeepsWhatACheckNeeds(t *testing.T) {
	rows := header +
		"a,2022-06-01,2022-06-10,JFK,LAX,248.60,100||300,200||400,UA||DL\n" +
		"b,2022-06-01,2022-06-10,JFK,LAX,250.00,100||310,200||400,UA||UA\n" + // same first departure and last arrival, dearer
		"c,2022-06-01,2022-06-10,JFK,LAX,250.10,100,401,UA\n" +
		"d,2022-06-01,2022-06-10,JFK,LAX,99.99,100||,200||,UA||UA\n" + // last arrival missing
		"e,2022-06-02,2022-06-10,JFK,LAX,1.00,100,200,UA\n"
	dir := t.TempDir()
	days, err := Slice(strings.NewReader(rows), dir)
	if err != nil || strings.Join(days, " ") != "2022-06-01 2022-06-02" {
		t.Fatalf("days %v, error %v", days, err)
	}
	day, err := ReadDay(filepath.Join(dir, "2022-06-01.csv"))
	if err != nil {
		t.Fatal(err)
	}
	want := []Ticket{
		{"JFK", "LAX", "2022-06-10", 100, 0, 9999, "UA"},
		{"JFK", "LAX", "2022-06-10", 100, 400, 24860, "UA"},
		{"JFK", "LAX", "2022-06-10", 100, 401, 25010, "UA"},
	}
	if got := day.On("JFK", "LAX", "2022-06-10"); fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("got  %v\nwant %v", got, want)
	}
}

func TestSlice_RefusesWhatItCannotTrust(t *testing.T) {
	for name, rows := range map[string]string{
		"a day that comes back":  header + "a,2022-06-01,2022-06-10,JFK,LAX,1.00,1,2,UA\nb,2022-06-02,2022-06-10,JFK,LAX,1.00,1,2,UA\nc,2022-06-01,2022-06-10,JFK,LAX,1.00,1,2,UA\n",
		"a fare that is no fare": header + "a,2022-06-01,2022-06-10,JFK,LAX,free,1,2,UA\n",
		"a missing column":       "legId,searchDate\na,2022-06-01\n",
		"a day that is a path":   header + "a,../x,2022-06-10,JFK,LAX,1.00,1,2,UA\n",
	} {
		if _, err := Slice(strings.NewReader(rows), t.TempDir()); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
}

// The checker proves something about trvl only while it shares no code with it.
func TestPackageUsesNoOtherTrvlCode(t *testing.T) {
	files, _ := filepath.Glob("*.go")
	if len(files) < 4 {
		t.Fatalf("found only %v", files)
	}
	for _, name := range files {
		src, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		f, err := parser.ParseFile(token.NewFileSet(), name, src, parser.ImportsOnly)
		if err != nil {
			t.Fatal(err)
		}
		for _, i := range f.Imports {
			if strings.Contains(i.Path.Value, "MikkoParkkola") {
				t.Errorf("%s imports %s", name, i.Path.Value)
			}
		}
	}
}

func TestScore_CountsEachKindOnce(t *testing.T) {
	day := roundTrip(t, []Ticket{
		ticket("JFK", "LAX", 10, 8, 14, 50000), ticket("JFK", "LAX", 11, 8, 14, 40000), ticket("EWR", "LAX", 10, 8, 14, 30000),
	})
	q := Question{Search: "2022-06-01", From: "JFK", To: "LAX", Depart: date(10)}
	offer := func(from string, d int) Offer {
		return Offer{Question: q, Status: Answered, Trip: Trip{Out: day.On(from, "LAX", date(d))}, Units: 5}
	}
	got := Score(map[string]*Day{"2022-06-01": day}, []Offer{
		offer("JFK", 11), offer("JFK", 10), offer("EWR", 10), {Question: q, Status: Unanswered, Units: 5}, {Question: q, Status: Unclear, Units: 5},
	})
	// Date scope: truth 400.00; 500.00 is 25 % over; EWR lies outside it.
	if r := got[ScopeDates]; r.Found != 1 || r.Missed != 1 || r.Outside != 1 || r.Unanswered != 1 || r.Unclear != 1 || r.WorstGap != 0.25 || r.MeanGap() != 0.125 || r.Units != 25 {
		t.Errorf("dates: %+v, mean gap %v", r, r.MeanGap())
	}
	// Every rule: truth is EWR at 300.00 + 25.00.
	if r := got[ScopeAll]; r.Found != 1 || r.Missed != 2 || r.Outside != 0 || r.Share() != 0.2 {
		t.Errorf("all: %+v, share %v", r, r.Share())
	}
}
