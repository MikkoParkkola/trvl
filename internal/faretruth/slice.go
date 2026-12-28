package faretruth

import (
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Day holds the tickets seen on one search day.
type Day struct {
	Search string
	places []string
	byDate map[[3]string][]Ticket
	byDep  map[[2]string][]Ticket // tickets with both instants, by departure
	best   map[asked]Trip
}

// NewDay sorts tickets for the checker.
func NewDay(search string, tickets []Ticket) *Day {
	d := &Day{Search: search, byDate: map[[3]string][]Ticket{}, byDep: map[[2]string][]Ticket{}, best: map[asked]Trip{}}
	seen := map[string]bool{}
	for _, t := range tickets {
		seen[t.From], seen[t.To] = true, true
		day, pair := [3]string{t.From, t.To, t.Date}, [2]string{t.From, t.To}
		d.byDate[day] = append(d.byDate[day], t)
		if t.timed() {
			d.byDep[pair] = append(d.byDep[pair], t)
		}
	}
	for p := range seen {
		d.places = append(d.places, p)
	}
	sort.Strings(d.places)
	for _, list := range d.byDate {
		sort.SliceStable(list, func(i, j int) bool { return list[i].Cents < list[j].Cents })
	}
	for _, list := range d.byDep {
		sort.SliceStable(list, func(i, j int) bool { return list[i].Dep < list[j].Dep })
	}
	return d
}

// On lists the tickets of a pair on a flight date, cheapest first.
func (d *Day) On(from, to, date string) []Ticket { return d.byDate[[3]string{from, to, date}] }

func (d *Day) leaving(from, to string) []Ticket { return d.byDep[[2]string{from, to}] }

var columns = []string{
	"searchDate", "flightDate", "startingAirport", "destinationAirport", "totalFare",
	"segmentsDepartureTimeEpochSeconds", "segmentsArrivalTimeEpochSeconds", "segmentsAirlineCode",
}

// Slice reads the fare record and writes one file for each search day into dir.
// Tickets that agree in all but price keep the cheapest; nothing else is
// dropped, because any other rule can lose the one ticket that connects.
func Slice(r io.Reader, dir string) ([]string, error) {
	in := csv.NewReader(r)
	in.ReuseRecord = true
	head, err := in.Read()
	if err != nil {
		return nil, fmt.Errorf("fare record: %w", err)
	}
	col := make([]int, len(columns))
	for i, name := range columns {
		col[i] = -1
		for j, h := range head {
			if h == name {
				col[i] = j
			}
		}
		if col[i] < 0 {
			return nil, fmt.Errorf("fare record has no column %s", name)
		}
	}
	var days []string
	done, search := map[string]bool{}, ""
	kept := map[Ticket]Ticket{}
	flush := func() error {
		if search == "" {
			return nil
		}
		days, done[search] = append(days, search), true
		err := writeDay(filepath.Join(dir, search+".csv"), kept)
		kept = map[Ticket]Ticket{}
		return err
	}
	for {
		rec, err := in.Read()
		if errors.Is(err, io.EOF) {
			err = flush()
			return days, err
		}
		if err != nil {
			return nil, fmt.Errorf("fare record: %w", err)
		}
		if day := rec[col[0]]; day != search {
			if _, err := time.Parse(time.DateOnly, day); err != nil {
				return nil, fmt.Errorf("fare record: search day %q", day)
			}
			if done[day] {
				return nil, fmt.Errorf("fare record: search day %s comes back", day)
			}
			if err := flush(); err != nil {
				return nil, err
			}
			search = strings.Clone(day)
		}
		fare, err := strconv.ParseFloat(rec[col[4]], 64)
		if err != nil || fare <= 0 {
			return nil, fmt.Errorf("fare record: fare %q", rec[col[4]])
		}
		first, _, _ := strings.Cut(rec[col[7]], "||")
		t := Ticket{
			From: strings.Clone(rec[col[2]]), To: strings.Clone(rec[col[3]]), Date: strings.Clone(rec[col[1]]),
			Dep: instant(rec[col[5]], 0), Arr: instant(rec[col[6]], -1),
		}
		key := t
		t.Cents, t.Airline = int64(math.Round(fare*100)), strings.Clone(first)
		if old, ok := kept[key]; !ok || t.Cents < old.Cents {
			kept[key] = t
		}
	}
}

// instant reads the first (0) or last (-1) of the instants of a ticket's flights.
func instant(list string, which int) int64 {
	parts := strings.Split(list, "||")
	if which < 0 {
		which = len(parts) - 1
	}
	v, err := strconv.ParseInt(parts[which], 10, 64)
	if err != nil || v < 0 {
		return 0
	}
	return v
}

func writeDay(path string, kept map[Ticket]Ticket) error {
	lines := make([]string, 0, len(kept))
	for _, t := range kept {
		lines = append(lines, fmt.Sprintf("%s,%s,%s,%d,%d,%d,%s\n", t.From, t.To, t.Date, t.Dep, t.Arr, t.Cents, t.Airline))
	}
	sort.Strings(lines) // the same record gives the same file, so its checksum means something
	return os.WriteFile(path, []byte(strings.Join(lines, "")), 0o600)
}

// ReadDay reads a file written by Slice.
func ReadDay(path string) (*Day, error) {
	raw, err := os.ReadFile(path) // #nosec G304 -- a developer tool reading the folder it was given
	if err != nil {
		return nil, err
	}
	recs, err := csv.NewReader(strings.NewReader(string(raw))).ReadAll()
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	tickets := make([]Ticket, 0, len(recs))
	for _, r := range recs {
		if len(r) != 7 {
			return nil, fmt.Errorf("%s: %d fields in a line, want 7", path, len(r))
		}
		var n [3]int64
		for i := range n {
			if n[i], err = strconv.ParseInt(r[3+i], 10, 64); err != nil {
				return nil, fmt.Errorf("%s: %w", path, err)
			}
		}
		tickets = append(tickets, Ticket{From: r[0], To: r[1], Date: r[2], Dep: n[0], Arr: n[1], Cents: n[2], Airline: r[6]})
	}
	return NewDay(strings.TrimSuffix(filepath.Base(path), ".csv"), tickets), nil
}
