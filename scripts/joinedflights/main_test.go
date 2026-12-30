package main

import (
	"fmt"
	"math"
	"strings"
	"testing"
)

const (
	fareHead   = "searchDate,flightDate,startingAirport,destinationAirport,isBasicEconomy,isNonStop,totalFare,segmentsDepartureTimeRaw,segmentsArrivalTimeRaw,segmentsDepartureAirportCode,segmentsArrivalAirportCode,segmentsAirlineCode\n"
	flightHead = "FlightDate,Marketing_Airline_Network,Origin,Dest,CRSDepTime,DepDelay,ArrDelay,Cancelled,Diverted,CRSElapsedTime,DivArrDelay\n"
)

// All times are in one time zone (-04:00), so every sum can be done by hand.
func fareRow(search, day, a, b, price string, legs ...string) string {
	var dep, arr, from, to, air []string
	for _, leg := range legs { // "NK ATL 08:00 BOS 10:00"
		p := strings.Fields(leg)
		air = append(air, p[0])
		from, dep = append(from, p[1]), append(dep, day+"T"+p[2]+":00.000-04:00")
		to, arr = append(to, p[3]), append(arr, day+"T"+p[4]+":00.000-04:00")
	}
	j := func(s []string) string { return strings.Join(s, "||") }
	return fmt.Sprintf("%s,%s,%s,%s,False,%t,%s,%s,%s,%s,%s,%s\n", search, day, a, b, len(legs) == 1, price, j(dep), j(arr), j(from), j(to), j(air))
}

func flightRow(day, air, a, dep, b string, minutes, late, cancelled int) string {
	return fmt.Sprintf("%s,%s,%s,%s,%s,%d,%d,%d.00,0.00,%d,\n", day, air, a, b, strings.ReplaceAll(dep, ":", ""), late, late, cancelled, minutes)
}

func world(t *testing.T, fares, flights string) *data {
	t.Helper()
	d := newData()
	if err := d.readFares(strings.NewReader(fareHead + fares)); err != nil {
		t.Fatal(err)
	}
	if err := d.readFlights(strings.NewReader(flightHead + flights)); err != nil {
		t.Fatal(err)
	}
	d.finish()
	return d
}

const (
	booked = "2022-06-07"
	day    = "2022-06-14"
	eve    = "2022-06-13"
)

// One case: a single ticket for 200, or 60 + 70 through CLT with a 4-hour change.
func plainFares() string {
	return fareRow(booked, day, "ATL", "BOS", "200", "DL ATL 09:00 BOS 11:00") +
		fareRow(booked, day, "ATL", "CLT", "60", "NK ATL 08:00 CLT 09:00") +
		fareRow(booked, day, "CLT", "BOS", "70", "F9 CLT 13:00 BOS 15:00") +
		fareRow(eve, day, "ATL", "BOS", "300", "DL ATL 19:00 BOS 21:00") +
		fareRow(eve, day, "CLT", "BOS", "250", "AA CLT 19:00 BOS 21:00")
}

func plainFlights(firstLate, firstCancelled, secondCancelled, singleCancelled int) string {
	return flightRow(day, "DL", "ATL", "09:00", "BOS", 120, 0, singleCancelled) +
		flightRow(day, "NK", "ATL", "08:00", "CLT", 60, firstLate, firstCancelled) +
		flightRow(day, "F9", "CLT", "13:00", "BOS", 120, 0, secondCancelled)
}

func only(t *testing.T, d *data, s setting) outcome {
	t.Helper()
	for _, o := range d.score(s) {
		if o.key.pair == (pair{"ATL", "BOS"}) { // the two halves are cases of their own
			return o
		}
	}
	t.Fatal("no case from ATL to BOS")
	return outcome{}
}

func near(t *testing.T, what string, got, want float64) {
	t.Helper()
	if math.Abs(got-want) > 0.005 {
		t.Errorf("%s = %.2f, want %.2f", what, got, want)
	}
}

func TestSavingByHand(t *testing.T) {
	d := world(t, plainFares(), plainFlights(0, 0, 0, 0))
	for _, c := range []struct {
		who          traveller
		airport      bool
		single, pick float64
		offered      bool
	}{
		{smallBag, false, 200, 130, true},
		{cabinBag, false, 200, 200, false},  // 130 + 43 + 62 = 235
		{checkedBag, false, 230, 222, true}, // 130 + 37 + 55
		{checkedBag, true, 230, 230, false}, // 130 + 70 + 79
	} {
		o := only(t, d, setting{who: c.who, atAirport: c.airport})
		near(t, "single", o.single, c.single)
		near(t, "pick", o.pick, c.pick)
		if o.offered != c.offered {
			t.Errorf("%+v offered = %v", c, o.offered)
		}
	}
}

func TestRepairs(t *testing.T) {
	for _, c := range []struct {
		name                     string
		late, first, second, one int
		s                        setting
		single, pick             float64
	}{
		{"change just made", 195, 0, 0, 0, setting{}, 200, 130},
		{"change missed: new CLT-BOS ticket", 196, 0, 0, 0, setting{}, 200, 130 + 250},
		{"a checked bag needs 90 minutes", 151, 0, 0, 0, setting{who: checkedBag}, 230, 222 + 250 + 30},
		{"first flight gone: money back, new ATL-BOS ticket", 0, 1, 0, 0, setting{}, 200, 70 + 300},
		{"second flight gone: money back, new CLT-BOS ticket", 0, 0, 1, 0, setting{}, 200, 60 + 250},
		{"single flight gone: money back, new ATL-BOS ticket", 0, 0, 0, 1, setting{}, 300, 130},
		{"hard case doubles the new ticket for both", 0, 1, 0, 1, setting{hard: true}, 600, 70 + 600},
	} {
		t.Run(c.name, func(t *testing.T) {
			d := world(t, plainFares(), plainFlights(c.late, c.first, c.second, c.one))
			o := only(t, d, c.s)
			near(t, "single", o.single, c.single)
			near(t, "pick", o.pick, c.pick)
		})
	}
}

// BASE.4: with the same flight gone from the same place, both kinds of ticket pay the same for the repair.
func TestSameTroubleSamePrice(t *testing.T) {
	fares := fareRow(booked, day, "ATL", "BOS", "200", "NK ATL 08:00 CLT 09:00", "NK CLT 13:00 BOS 15:00") +
		fareRow(booked, day, "ATL", "CLT", "60", "NK ATL 08:00 CLT 09:00") +
		fareRow(booked, day, "CLT", "BOS", "70", "NK CLT 13:00 BOS 15:00") +
		fareRow(eve, day, "ATL", "BOS", "300", "DL ATL 19:00 BOS 21:00") +
		fareRow(eve, day, "CLT", "BOS", "250", "AA CLT 19:00 BOS 21:00")
	for _, gone := range []string{"first", "second"} {
		f, s := 0, 1
		if gone == "first" {
			f, s = 1, 0
		}
		d := world(t, fares, flightRow(day, "NK", "ATL", "08:00", "CLT", 60, 0, f)+flightRow(day, "NK", "CLT", "13:00", "BOS", 120, 0, s))
		o := only(t, d, setting{})
		newTicket, singleBack, joinedBack := 300.0, 200.0, 60.0
		if gone == "second" {
			newTicket, singleBack, joinedBack = 250, 100, 70
		}
		near(t, gone+" single repair", o.single-200+singleBack, newTicket)
		near(t, gone+" joined repair", o.pick-130+joinedBack, newTicket)
	}
}

func TestFreeSeatAfterCancellation(t *testing.T) {
	later := flightRow(day, "DL", "ATL", "15:00", "BOS", 120, 0, 0)
	d := world(t, plainFares(), plainFlights(0, 0, 0, 1)+later)
	near(t, "main case", only(t, d, setting{}).single, 200)
	near(t, "hard case", only(t, d, setting{hard: true}).single, 600)
}

func TestMovedGoneAndUnknown(t *testing.T) {
	rest := flightRow(day, "NK", "ATL", "08:00", "CLT", 60, 0, 0) + flightRow(day, "F9", "CLT", "13:00", "BOS", 120, 0, 0)
	moved := world(t, plainFares(), rest+flightRow(day, "DL", "ATL", "09:20", "BOS", 120, 0, 0))
	near(t, "moved", only(t, moved, setting{hard: true}).single, 200)
	gone := world(t, plainFares(), rest+flightRow("2022-06-16", "DL", "ATL", "09:00", "BOS", 120, 0, 0))
	near(t, "gone", only(t, gone, setting{}).single, 300)
	unknown := world(t, plainFares(), rest)
	near(t, "unknown, main", only(t, unknown, setting{}).single, 200)
	near(t, "unknown, hard", only(t, unknown, setting{hard: true}).single, 600)
}

func TestOnlyAtTheSameAirport(t *testing.T) {
	fares := fareRow(booked, day, "ATL", "BOS", "200", "DL ATL 09:00 BOS 11:00") +
		fareRow(booked, day, "ATL", "DFW", "20", "DL ATL 08:00 DAL 09:00") +
		fareRow(booked, day, "DFW", "BOS", "20", "AA DFW 13:00 BOS 15:00")
	if o := only(t, world(t, fares, ""), setting{}); o.offered {
		t.Error("joined a flight into Love Field with one out of Dallas/Fort Worth")
	}
}

func TestChangeUnderThreeHoursIsNotOffered(t *testing.T) {
	fares := strings.Replace(plainFares(), "T13:00", "T11:59", 1)
	if o := only(t, world(t, fares, ""), setting{}); o.offered {
		t.Error("offered a change of less than three hours")
	}
}

// The second rule may not see anything that happened after the booking day.
func TestSecondRuleDoesNotLookAhead(t *testing.T) {
	past := ""
	for i := range 300 {
		past += flightRow("2022-02-01", "NK", "ATL", "08:00", "CLT", 60, i, 0)
	}
	s := setting{priced: true}
	a := only(t, world(t, plainFares(), past+plainFlights(0, 0, 0, 0)), s)
	b := only(t, world(t, strings.ReplaceAll(plainFares(), ",250,", ",999,"), past+plainFlights(300, 0, 1, 0)), s)
	if a.offered != b.offered || a.expected != b.expected {
		t.Errorf("the choice changed with the future: %+v, %+v", a, b)
	}
	if a.expected <= 130 {
		t.Errorf("expected cost %.2f leaves out the risk", a.expected)
	}
}

func TestSealedDaysAreRefused(t *testing.T) {
	err := newData().readFares(strings.NewReader(fareHead + fareRow("2022-09-03", "2022-09-10", "ATL", "BOS", "1", "DL ATL 09:00 BOS 11:00")))
	if err == nil {
		t.Error("read a sealed departure")
	}
	d := newData()
	if err := d.readFlights(strings.NewReader(flightHead + flightRow("2022-09-10", "DL", "ATL", "09:00", "BOS", 60, 0, 0))); err != nil {
		t.Fatal(err)
	}
	if len(d.flights) != 0 {
		t.Error("kept a sealed flight")
	}
}

func TestRange(t *testing.T) {
	var same []outcome
	for w := range 10 {
		same = append(same, outcome{week: w, single: 100, pick: 100})
	}
	if s := summarise(same); s.saving != 0 || s.low != 0 || s.high != 0 {
		t.Errorf("the single ticket against itself gives %+v, want exactly 0", s)
	}
	mixed := append([]outcome{}, same...)
	mixed[0].pick = 50
	s := summarise(mixed)
	near(t, "saving", s.saving*100, 5)
	if s.low < 0 || s.low >= s.saving || s.high <= s.saving {
		t.Errorf("range %.3f to %.3f around %.3f", s.low, s.high, s.saving)
	}
}

// The two rules are compared case by case, whatever order the cases come in.
func TestRulesComparedCaseByCase(t *testing.T) {
	one, two := caseKey{pair{"ATL", "BOS"}, 1, 8}, caseKey{pair{"BOS", "ATL"}, 1, 8}
	plain := []outcome{{key: one, week: 1, single: 300, pick: 100}, {key: two, week: 1, single: 300, pick: 200}}
	priced := []outcome{{key: two, week: 1, single: 310, pick: 170}, {key: one, week: 1, single: 300, pick: 100}}
	near(t, "gain", summarise(against(plain, priced)).saving*100, 10)
	near(t, "gain over itself", summarise(against(plain, plain)).saving, 0)
}

func TestVerdictTable(t *testing.T) {
	for _, c := range []struct {
		main, hard [3]int
		want       string
	}{
		{[3]int{2, 2, 2}, [3]int{2, 2, 2}, "GO ON"},
		{[3]int{0, 2, 2}, [3]int{0, 2, 2}, "GO ON"},
		{[3]int{2, 1, 2}, [3]int{2, 0, 2}, "NARROW: the saving holds only for: small bag, checked bag."},
		{[3]int{2, 0, 0}, [3]int{1, 0, 0}, "STOP: no traveller surely saves money. It holds in the main case"},
		{[3]int{}, [3]int{}, "STOP"},
	} {
		if got := verdict(c.main, c.hard); !strings.HasPrefix(got, c.want) {
			t.Errorf("%v %v: %s", c.main, c.hard, got)
		}
	}
}

// With no late fare anywhere near, a repair still costs the usual late price, never nothing.
func TestRepairIsNeverFree(t *testing.T) {
	fares := fareRow(booked, day, "ATL", "BOS", "200", "DL ATL 09:00 BOS 11:00") +
		fareRow(eve, day, "DEN", "SFO", "333", "UA DEN 09:00 SFO 11:00")
	d := world(t, fares, flightRow(day, "DL", "ATL", "09:00", "BOS", 120, 0, 1))
	near(t, "single", only(t, d, setting{}).single, 333)
}

// A flight lost late in the evening is repaired the next day, with a night in between.
func TestLateEveningNeedsANight(t *testing.T) {
	fares := fareRow(booked, day, "ATL", "BOS", "200", "DL ATL 23:30 BOS 23:59") +
		fareRow(day, "2022-06-15", "ATL", "BOS", "300", "DL ATL 09:00 BOS 11:00")
	d := world(t, fares, flightRow(day, "DL", "ATL", "23:30", "BOS", 29, 0, 1))
	near(t, "single", only(t, d, setting{}).single, 450)
}

func TestBothFlightsGoneBothPaidBack(t *testing.T) {
	d := world(t, plainFares(), plainFlights(0, 1, 1, 0))
	near(t, "pick", only(t, d, setting{}).pick, 300)
}
