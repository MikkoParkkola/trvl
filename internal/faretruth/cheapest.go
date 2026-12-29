package faretruth

import (
	"bufio"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"slices"
	"strconv"
	"time"
)

const (
	maxLead       = 60 // days between search and travel; later travel is not used
	none    int32 = 0  // no fare recorded
)

// Table holds the cheapest fare of each route and travel day on each search day.
type Table struct {
	start  time.Time
	places []string
	days   []int     // search days with a record, counted from start
	cents  [][]int32 // by search day, then route and lead
}

// option is one thing a supplier can be asked: a route and the days until travel.
type option struct{ route, lead int }

func newTable(start time.Time, places []string) *Table {
	return &Table{start: start, places: places}
}

func (t *Table) routes() int { return len(t.places) * len(t.places) }

func (t *Table) route(from, to string) int {
	return slices.Index(t.places, from)*len(t.places) + slices.Index(t.places, to)
}

func (t *Table) addDay(day int) {
	t.days = append(t.days, day)
	for len(t.cents) <= day {
		t.cents = append(t.cents, nil)
	}
	t.cents[day] = make([]int32, t.routes()*(maxLead+1))
}

func (t *Table) set(day int, o option, cents int32) { t.cents[day][o.route*(maxLead+1)+o.lead] = cents }

func (t *Table) fare(day int, o option) int32 { return t.cents[day][o.route*(maxLead+1)+o.lead] }

// WriteCheapest reads the day files made by Slice and writes one line for each
// search day, route and travel day: the cheapest fare in cents.
func WriteCheapest(w io.Writer, dir string) error {
	files, err := filepath.Glob(filepath.Join(dir, "*.csv"))
	if err != nil {
		return err
	}
	if len(files) == 0 {
		return fmt.Errorf("no day files in %s", dir)
	}
	out := bufio.NewWriter(w)
	for _, f := range files {
		day, err := ReadDay(f)
		if err != nil {
			return err
		}
		keys := make([][3]string, 0, len(day.byDate))
		for k := range day.byDate {
			keys = append(keys, k)
		}
		slices.SortFunc(keys, func(a, b [3]string) int { return slices.Compare(a[:], b[:]) })
		for _, k := range keys {
			if _, err := fmt.Fprintf(out, "%s,%s,%s,%s,%d\n", day.Search, k[0], k[1], k[2], day.byDate[k][0].Cents); err != nil {
				return err
			}
		}
	}
	return out.Flush()
}

// ReadCheapest reads what WriteCheapest wrote.
func ReadCheapest(r io.Reader) (*Table, error) {
	type row struct {
		day, from, to, lead int
		cents               int32
	}
	var (
		rows   []row
		start  time.Time
		found  = map[string]int{}
		places []string
	)
	place := func(name string) int {
		i, ok := found[name]
		if !ok {
			i = len(places)
			found[name], places = i, append(places, name)
		}
		return i
	}
	in := csv.NewReader(r)
	in.FieldsPerRecord = 5
	for {
		rec, err := in.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("fare table: %w", err)
		}
		search, errSearch := time.Parse(time.DateOnly, rec[0])
		travel, errTravel := time.Parse(time.DateOnly, rec[3])
		cents, errCents := strconv.ParseInt(rec[4], 10, 32)
		if err := errors.Join(errSearch, errTravel, errCents); err != nil {
			return nil, fmt.Errorf("fare table: %w", err)
		}
		if len(rows) == 0 {
			start = search
		}
		n := row{day: daysBetween(start, search), from: place(rec[1]), to: place(rec[2]), lead: daysBetween(search, travel), cents: int32(cents)}
		if n.cents <= 0 || n.lead < 0 || len(rows) > 0 && n.day < rows[len(rows)-1].day {
			return nil, fmt.Errorf("fare table: line %v", rec)
		}
		rows = append(rows, n)
	}
	if len(rows) == 0 {
		return nil, errors.New("fare table: empty")
	}
	t := newTable(start, places)
	for i, n := range rows {
		if i == 0 || n.day != rows[i-1].day {
			t.addDay(n.day)
		}
		if n.lead <= maxLead {
			t.set(n.day, option{n.from*len(places) + n.to, n.lead}, n.cents)
		}
	}
	return t, nil
}

func daysBetween(a, b time.Time) int { return int(b.Sub(a) / (24 * time.Hour)) }
