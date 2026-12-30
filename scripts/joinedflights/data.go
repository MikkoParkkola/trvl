package main

import (
	"archive/zip"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Departures from this day on belong to the sealed final test and are never used.
var sealed = dayOf("2022-09-10")

// leg is one flight on a ticket. Times are minutes since 1970, in UTC.
type leg struct {
	airline, from, to string
	dep, arr          int
	zoneFrom, zoneTo  int // minutes to add for local time
}

func (l leg) localDay() int { return (l.dep + l.zoneFrom) / 1440 }

type fare struct {
	search, day int
	a, b        string // the searched airports
	basic       bool
	price       float64
	legs        []leg
}

// flight is one flight in the US records, sold by airline; dep is the planned local minute of the day.
type flight struct {
	dep, minutes     int
	depLate, arrLate int
	cancelled        bool
}

type route struct {
	airline, from, to string
	day               int
}

type pair struct{ from, to string }

type caseKey struct {
	pair
	search, day int
}

type datedPrice struct {
	day   int
	price float64
}

type delayKey struct {
	airline string
	block   int // three hours each; -1 is the whole day
}

type data struct {
	fares     map[caseKey][]fare // searches 7, 21 and 45 days ahead
	late      map[caseKey][]fare // searches 1 day ahead, by the airport they leave from; key.search is 0
	flights   map[route][]flight
	delays    map[delayKey][]int // January to March: minutes late on arrival
	cancelled map[string][2]int  // January to March: cancelled, all
	latePrice map[pair][]datedPrice
	unpriced  int // fares of airlines without a bag fee in the table
}

func newData() *data {
	return &data{
		fares: map[caseKey][]fare{}, late: map[caseKey][]fare{}, flights: map[route][]flight{},
		delays: map[delayKey][]int{}, cancelled: map[string][2]int{},
		latePrice: map[pair][]datedPrice{},
	}
}

func dayOf(s string) int {
	t, err := time.Parse(time.DateOnly, s)
	if err != nil {
		return -1
	}
	return int(t.Unix() / 86400)
}

// table reads a CSV with a header and gives each row to use as a lookup by column name.
func table(r io.Reader, names []string, use func([]string) error) error {
	c := csv.NewReader(r)
	c.ReuseRecord = true
	head, err := c.Read()
	if err != nil {
		return err
	}
	at := make([]int, len(names))
	for i, n := range names {
		if at[i] = slices.Index(head, n); at[i] < 0 {
			return fmt.Errorf("no column %q", n)
		}
	}
	row := make([]string, len(names))
	for {
		rec, err := c.Read()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		for i, j := range at {
			row[i] = strings.Clone(rec[j])
		}
		if err := use(row); err != nil {
			line, _ := c.FieldPos(0)
			return fmt.Errorf("line %d: %w", line, err)
		}
	}
}

func clock(s string) (minutes, zone int, err error) {
	t, err := time.Parse("2006-01-02T15:04:05.000-07:00", s)
	if err != nil {
		return 0, 0, err
	}
	_, seconds := t.Zone()
	return int(t.Unix() / 60), seconds / 60, nil
}

func (d *data) readFares(r io.Reader) error {
	names := []string{"searchDate", "flightDate", "startingAirport", "destinationAirport", "isBasicEconomy", "totalFare",
		"segmentsDepartureTimeRaw", "segmentsArrivalTimeRaw", "segmentsDepartureAirportCode", "segmentsArrivalAirportCode", "segmentsAirlineCode"}
	return table(r, names, func(v []string) error {
		f := fare{search: dayOf(v[0]), day: dayOf(v[1]), a: v[2], b: v[3], basic: v[4] == "True"}
		if f.search < 0 || f.day < 0 {
			return errors.New("bad date")
		}
		if f.day >= sealed {
			return errors.New("this departure is sealed for the final test")
		}
		var err error
		if f.price, err = strconv.ParseFloat(v[5], 64); err != nil {
			return err
		}
		var parts [5][]string
		for i := range parts {
			parts[i] = strings.Split(v[6+i], "||")
			if len(parts[i]) != len(parts[0]) {
				return errors.New("flights on the ticket do not line up")
			}
		}
		for i := range parts[0] {
			l := leg{from: parts[2][i], to: parts[3][i], airline: parts[4][i]}
			if l.dep, l.zoneFrom, err = clock(parts[0][i]); err != nil {
				return err
			}
			if l.arr, l.zoneTo, err = clock(parts[1][i]); err != nil {
				return err
			}
			f.legs = append(f.legs, l)
		}
		if _, known := fees[f.legs[0].airline]; !known {
			d.unpriced++
			return nil
		}
		switch f.day - f.search {
		case 1:
			k := caseKey{pair{f.legs[0].from, f.b}, 0, f.day}
			d.late[k] = append(d.late[k], f)
		case 7, 21, 45:
			k := caseKey{pair{f.a, f.b}, f.search, f.day}
			d.fares[k] = append(d.fares[k], f)
		}
		return nil
	})
}

func (d *data) readFlights(r io.Reader) error {
	names := []string{"FlightDate", "Marketing_Airline_Network", "Origin", "Dest", "CRSDepTime", "DepDelay", "ArrDelay", "Cancelled", "Diverted", "CRSElapsedTime", "DivArrDelay"}
	learnUntil := dayOf("2022-04-01")
	return table(r, names, func(v []string) error {
		day := dayOf(v[0])
		if day < 0 {
			return errors.New("bad date")
		}
		if day >= sealed {
			return nil
		}
		hhmm := number(v[4])
		f := flight{dep: hhmm/100*60 + hhmm%100, minutes: number(v[9]), depLate: number(v[5]), arrLate: number(v[6]), cancelled: number(v[7]) == 1}
		if number(v[8]) == 1 { // landed elsewhere first; some never arrive by air
			if f.arrLate = number(v[10]); v[10] == "" {
				f.arrLate = 360
			}
		}
		if day < learnUntil {
			c := d.cancelled[v[1]]
			c[1]++
			if f.cancelled {
				c[0]++
			} else {
				for _, k := range []delayKey{{v[1], f.dep / 180}, {v[1], -1}, {"", -1}} {
					d.delays[k] = append(d.delays[k], f.arrLate)
				}
			}
			d.cancelled[v[1]] = c
			return nil
		}
		k := route{v[1], v[2], v[3], day}
		d.flights[k] = append(d.flights[k], f)
		return nil
	})
}

// number reads whole minutes; the records write 12 as "12.00" and nothing as "".
func number(s string) int {
	x, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return 0
	}
	return int(x)
}

// finish sorts what the lookups need.
func (d *data) finish() {
	for _, f := range d.flights {
		slices.SortFunc(f, func(a, b flight) int { return a.dep - b.dep })
	}
	for _, m := range d.delays {
		slices.Sort(m)
	}
	for k, fares := range d.late {
		cheapest := fares[0].price
		for _, f := range fares {
			cheapest = min(cheapest, f.price)
		}
		d.latePrice[k.pair] = append(d.latePrice[k.pair], datedPrice{k.day, cheapest})
	}
	for _, prices := range d.latePrice {
		slices.SortFunc(prices, func(a, b datedPrice) int { return a.day - b.day })
	}
}

// middle is the median.
func middle(prices []float64) float64 {
	all := slices.Sorted(slices.Values(prices))
	return (all[(len(all)-1)/2] + all[len(all)/2]) / 2
}

// load reads the fares and every zip of flight records in a folder.
func load(faresPath, folder string) (*data, error) {
	d := newData()
	file, err := os.Open(filepath.Clean(faresPath)) // #nosec G304 G703 -- reading the file named on the command line is this tool's job.
	if err != nil {
		return nil, err
	}
	defer func() { _ = file.Close() }()
	if err := d.readFares(file); err != nil {
		return nil, fmt.Errorf("fares: %w", err)
	}
	zips, err := filepath.Glob(filepath.Join(filepath.Clean(folder), "*.zip"))
	if err != nil {
		return nil, err
	}
	if len(zips) != 9 {
		return nil, fmt.Errorf("%d months of flight records, want January to September", len(zips))
	}
	for _, name := range zips {
		if err := d.readZip(name); err != nil {
			return nil, fmt.Errorf("%s: %w", filepath.Base(name), err)
		}
	}
	d.finish()
	return d, nil
}

func (d *data) readZip(name string) error {
	z, err := zip.OpenReader(name)
	if err != nil {
		return err
	}
	defer func() { _ = z.Close() }()
	for _, f := range z.File {
		if !strings.HasSuffix(f.Name, ".csv") {
			continue
		}
		r, err := f.Open()
		if err != nil {
			return err
		}
		defer func() { _ = r.Close() }()
		return d.readFlights(r)
	}
	return errors.New("no table inside")
}
