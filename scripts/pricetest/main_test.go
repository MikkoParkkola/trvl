package main

import (
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/MikkoParkkola/trvl/internal/points"
)

var testDay = time.Date(2027, 1, 5, 0, 0, 0, 0, time.UTC)

func TestDrawIsFixedByTheDay(t *testing.T) {
	airports := testAirports(t)
	first, again, other := draw(testDay, airports), draw(testDay, airports), draw(testDay.AddDate(0, 0, 1), airports)
	if !slices.Equal(first, again) {
		t.Fatal("the same day drew other questions")
	}
	if slices.Equal(first, other) {
		t.Fatal("another day drew the same questions")
	}
	// Written down so that a change of the drawing method cannot pass unseen.
	if got, want := fmt.Sprintf("%s-%s %s %d nights", first[0].From, first[0].To, first[0].Leave.Format(time.DateOnly), days(first[0].Leave, first[0].Return)), "BGY-LTO 2027-04-29 8 nights"; got != want {
		t.Errorf("first question = %s, want %s", got, want)
	}
	short, pairs := 0, map[string]bool{}
	for i, q := range first {
		km := points.GreatCircleDistanceKm(q.From, q.To)
		if km < 500 {
			t.Errorf("%s-%s is only %d km", q.From, q.To, km)
		}
		if km <= 4000 {
			short++
		}
		if pairs[q.From+q.To] {
			t.Errorf("%s-%s drawn twice", q.From, q.To)
		}
		pairs[q.From+q.To] = true
		ahead, stay := days(testDay, q.Leave), days(q.Leave, q.Return)
		if q.Number != i+1 || ahead < 14 || ahead > 120 || stay < 3 || stay > 14 {
			t.Errorf("question %d: number %d, %d days ahead, %d days there", i+1, q.Number, ahead, stay)
		}
	}
	if len(first) != 20 || short != 10 {
		t.Errorf("%d questions, %d short; want 20 and 10", len(first), short)
	}
}

func days(a, b time.Time) int { return int(b.Sub(a).Hours() / 24) }

func testAirports(t *testing.T) map[string][]string {
	t.Helper()
	codes, err := largeAirports("../../internal/models/data/airport_coords.csv")
	if err != nil {
		t.Fatal(err)
	}
	return codes
}

// row is a checked answer of question 1 that is right in every way.
func row(change func(*check)) check {
	at := time.Date(2027, 1, 5, 10, 0, 0, 0, time.UTC)
	c := check{Question: 1, Letter: "a", AnsweredAt: at, Quoted: 10000, Trip: "real", Seller: 10000,
		Link: "works", Lowest: 10000, CheckedAt: at.Add(10 * time.Minute)}
	if change != nil {
		change(&c)
	}
	return c
}

func TestOneAnswer(t *testing.T) {
	type want struct{ right, good, real, link string }
	yes := want{"1/1", "1/1", "1/1", "1/1"}
	for name, tc := range map[string]struct {
		change func(*check)
		want   want
	}{
		"right": {nil, yes},
		"a flight that is not there is wrong, not unchecked": {func(c *check) { c.Trip, c.Seller, c.Link = "none", 0, "broken" }, want{"0/1", "0/1", "0/1", "0/1"}},
		"sold out":                {func(c *check) { c.Trip, c.Seller = "sold_out", 0 }, want{"0/1", "0/1", "1/1", "1/1"}},
		"sold out, seen too late": {func(c *check) { c.Trip, c.Seller, c.CheckedAt = "sold_out", 0, c.AnsweredAt.Add(2*time.Hour) }, want{"0/0", "0/0", "1/1", "1/1"}},
		"5% above":                {func(c *check) { c.Quoted = 10500 }, yes},
		"a cent more":             {func(c *check) { c.Quoted = 10501 }, want{"0/1", "1/1", "1/1", "1/1"}},
		"5% below":                {func(c *check) { c.Quoted = 9500 }, yes},
		"a cent less":             {func(c *check) { c.Quoted = 9499 }, want{"0/1", "1/1", "1/1", "1/1"}},
		"60 minutes":              {func(c *check) { c.CheckedAt = c.AnsweredAt.Add(time.Hour) }, yes},
		"61 minutes":              {func(c *check) { c.CheckedAt = c.AnsweredAt.Add(61 * time.Minute) }, want{"0/0", "0/0", "1/1", "1/1"}},
		"price not seen":          {func(c *check) { c.Seller = 0 }, want{"0/0", "0/0", "1/1", "1/1"}},
		"nothing could be seen":   {func(c *check) { c.Trip, c.Seller, c.Link = "unchecked", 0, "unchecked" }, want{"0/0", "0/0", "0/0", "0/0"}},
		"10% above the lowest":    {func(c *check) { c.Quoted, c.Seller, c.Lowest = 11000, 11000, 10000 }, yes},
		"dearer than that":        {func(c *check) { c.Quoted, c.Seller, c.Lowest = 11001, 11001, 10000 }, want{"1/1", "0/1", "1/1", "1/1"}},
	} {
		t.Run(name, func(t *testing.T) {
			s := tally([]check{row(tc.change)}, 1)
			got := want{s.Right.String(), s.Good.String(), s.Real.String(), s.Link.String()}
			if got != tc.want {
				t.Errorf("right, good, real, link = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestNoAnswerLowersTheAnswerRateOnly(t *testing.T) {
	none := check{Question: 2, Letter: "a", AnsweredAt: row(nil).AnsweredAt}
	s := tally([]check{row(nil), none}, 2)
	if s.Right.String() != "1/1" || s.RightOfAll.String() != "1/2" || s.Answered.String() != "1/2" {
		t.Errorf("right %v, of all %v, answered %v", s.Right, s.RightOfAll, s.Answered)
	}
}

func TestTheLowestTotalCountsForBothAnswers(t *testing.T) {
	rows := []check{
		row(func(c *check) { c.Quoted, c.Seller, c.Lowest = 20000, 20000, 20000 }),
		row(func(c *check) { c.Letter, c.Lowest = "b", 20000 }),
	}
	shareLowest(rows)
	if s := tally(rows[:1], 1); s.Good.String() != "0/1" {
		t.Errorf("a price twice the other answer's counts as good: %v", s.Good)
	}
}

func TestReadChecksRefuses(t *testing.T) {
	const (
		head = "question,letter,check_before,quoted_eur,trip,seller_eur,link,lowest_eur,checked_at\n"
		good = "1,a,,100,real,100.5,works,99,2027-01-05T10:10:00Z\n"
		b    = "1,b,,no,,,,,\n"
	)
	if rows, err := readChecks(strings.NewReader(head + good + b)); err != nil || len(rows) != 2 || rows[0].Seller != 10050 {
		t.Fatalf("a good file: %v, %v", rows, err)
	}
	for name, body := range map[string]string{
		"twice the same row":      good + good + b,
		"half a question":         good,
		"unknown trip":            strings.Replace(good, "real", "maybe", 1) + b,
		"unknown link":            strings.Replace(good, "works", "ok", 1) + b,
		"unknown letter":          strings.Replace(good, "1,a", "1,c", 1) + b,
		"not looked at":           good + "1,b,,,,,,,\n",
		"half filled in":          "1,a,,100,,,,,\n" + b,
		"no quote but a trip":     "1,a,,no,real,,works,,\n" + b,
		"amount below zero":       strings.Replace(good, "100.5", "-5", 1) + b,
		"amount zero":             strings.Replace(good, "100.5", "0", 1) + b,
		"three decimals":          strings.Replace(good, "100.5", "100.505", 1) + b,
		"not a number":            strings.Replace(good, "100.5", "NaN", 1) + b,
		"a price without a time":  "1,a,,100,real,100,works,99,\n" + b,
		"sold out without a time": "1,a,,100,sold_out,,works,99,\n" + b,
		"a price for no trip":     strings.Replace(good, "real", "none", 1) + b,
		"two lowest totals":       good + "1,b,,100,real,100,works,98,2027-01-05T10:10:00Z\n",
	} {
		if _, err := readChecks(strings.NewReader(head + body)); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	for _, h := range []string{"question,letter\n1,a\n", strings.Replace(head, "trip", "letter", 1) + good + b} {
		if _, err := readChecks(strings.NewReader(h)); err == nil {
			t.Errorf("wrong columns: accepted\n%s", h)
		}
	}
}

func TestWilson(t *testing.T) {
	// Newcombe 1998, table I, method 3: 81 of 263 and 15 of 148.
	for _, tc := range []struct {
		s         share
		low, high float64
	}{{share{81, 263}, 0.2553, 0.3662}, {share{15, 148}, 0.0624, 0.1605}, {share{0, 20}, 0, 0.1611}} {
		low, high := tc.s.wilson()
		if math.Abs(low-tc.low) > 0.0001 || math.Abs(high-tc.high) > 0.0001 {
			t.Errorf("%v: %.4f to %.4f, want %.4f to %.4f", tc.s, low, high, tc.low, tc.high)
		}
	}
	if got := (share{}).percent(); got != "not available" {
		t.Errorf("nothing checked reads %q", got)
	}
}

func at(d time.Time) func() time.Time { return func() time.Time { return d } }

var ten = testDay.Add(10 * time.Hour)

const used = "claude 1, trvl 2"

func fine(string, string) (reply, error) {
	return reply{Text: "x", Raw: []byte("{}"), Cost: 0.25, Time: 90 * time.Second}, nil
}

func drawn(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if err := writeDraw(dir, testDay, testAirports(t)); err != nil {
		t.Fatal(err)
	}
	return dir
}

// fill writes the same check for each of the first n questions.
func fill(t *testing.T, dir string, n int, cells string) {
	t.Helper()
	out := strings.Join(checkColumns, ",") + "\n"
	for q := 1; q <= n; q++ {
		out += fmt.Sprintf("%d,a,,%s\n%d,b,,%s\n", q, cells, q, cells)
	}
	if err := os.WriteFile(filepath.Join(dir, "checks.csv"), []byte(out), 0o600); err != nil {
		t.Fatal(err)
	}
}

const (
	noQuote = "no,,,,,"
	allGood = "100,real,100,works,100,2027-01-05T10:10:00Z"
)

// day asks n questions and gives every answer the same check.
func day(t *testing.T, n int, cells string, ask runner) string {
	t.Helper()
	dir := drawn(t)
	for q := 1; q <= n; q++ {
		if err := askNext(dir, at(ten), used, ask); err != nil {
			t.Fatal(err)
		}
		fill(t, dir, q, cells)
	}
	return dir
}

func scored(t *testing.T, dir string) string {
	t.Helper()
	report, err := scoreDir(dir, "")
	if err != nil {
		t.Fatal(err)
	}
	return report
}

func TestAskGivesOnlyOneSideTrvl(t *testing.T) {
	type call struct{ side, prompt string }
	var calls []call
	dir := day(t, 20, noQuote, func(side, prompt string) (reply, error) {
		calls = append(calls, call{side, prompt})
		return fine(side, prompt)
	})
	firstWith := 0
	for i := 0; i < len(calls); i += 2 {
		a, b := calls[i], calls[i+1]
		if a.prompt != b.prompt || a.side == b.side {
			t.Fatalf("question %d: %v and %v", i/2+1, a, b)
		}
		if a.side == withTrvl {
			firstWith++
		}
	}
	if len(calls) != 40 || firstWith == 0 || firstWith == 20 {
		t.Errorf("%d calls, trvl first in %d of 20", len(calls), firstWith)
	}
	if err := askNext(dir, at(ten), used, nil); !errors.Is(err, errAllAsked) {
		t.Errorf("a 21st question: %v", err)
	}
	if r := scored(t, dir); strings.Contains(r, "Not finished") || !strings.Contains(r, "Day 2027-01-05") {
		t.Errorf("a whole day reads:\n%s", r)
	}
}

func TestAskRefuses(t *testing.T) {
	dir := day(t, 1, noQuote, fine)
	if err := askNext(dir, at(testDay.AddDate(0, 0, 1)), used, fine); err == nil {
		t.Error("asked on another day")
	}
	if err := askNext(dir, at(ten), "claude 9, trvl 2", fine); err == nil {
		t.Error("asked with another version")
	}
	if err := writeDraw(dir, testDay, testAirports(t)); err == nil {
		t.Error("drew over a day that was started")
	}
	if err := askNext(dir, at(ten), used, fine); err != nil {
		t.Fatal(err)
	}
	checks, err := os.ReadFile(filepath.Join(dir, "checks.csv"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(checks), "2,b,2027-01-05T11:00:00Z") || strings.Contains(string(checks), "trvl") {
		t.Errorf("checks.csv should give the time limit and not the side:\n%s", checks)
	}
	if err := askNext(dir, at(ten), used, fine); err == nil {
		t.Error("asked on while the last answers were not checked")
	}
	if _, err := scoreDir(dir, ""); err == nil {
		t.Error("scored answers that nobody checked")
	}
}

func TestAFailedQuestionIsLeftOutForBoth(t *testing.T) {
	calls := 0
	dir := drawn(t)
	broken := func(side, prompt string) (reply, error) {
		if calls++; calls == 2 {
			return reply{}, errors.New("broke off")
		}
		return fine(side, prompt)
	}
	for range 2 {
		if err := askNext(dir, at(ten), used, broken); err != nil {
			t.Fatal(err)
		}
	}
	if calls != 4 {
		t.Fatalf("%d calls, want 4: a failed question is not asked again", calls)
	}
	path := filepath.Join(dir, "checks.csv")
	if err := os.WriteFile(path, []byte(strings.Join(checkColumns, ",")+"\n2,a,,"+allGood+"\n2,b,,"+allGood+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	report := scored(t, dir)
	for _, want := range []string{"1 asked", "1 failed", "too small to rank anyone", "Not finished: 2 of 20"} {
		if !strings.Contains(report, want) {
			t.Errorf("report lacks %q:\n%s", want, report)
		}
	}
}

func TestAnInterruptedQuestionIsNotAskedAgain(t *testing.T) {
	dir := day(t, 1, noQuote, fine)
	first := filepath.Join(dir, "answers", "02-a.md")
	if err := os.WriteFile(first, []byte("seen"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := askNext(dir, at(ten), used, nil); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(first); string(got) != "seen" {
		t.Error("the first answer was overwritten")
	}
	if r := scored(t, dir); !strings.Contains(r, "1 failed") {
		t.Errorf("the interrupted question is not counted as failed:\n%s", r)
	}
}

func TestAStoppedRunCountsAsFailed(t *testing.T) {
	dir := day(t, 1, noQuote, fine)
	func() {
		defer func() { _ = recover() }()
		_ = askNext(dir, at(ten), used, func(string, string) (reply, error) { panic("stopped") })
	}()
	if err := askNext(dir, at(ten), used, nil); err != nil { // nil: asking again would crash
		t.Fatal(err)
	}
	if r := scored(t, dir); !strings.Contains(r, "1 failed") {
		t.Errorf("the stopped question is not counted as failed:\n%s", r)
	}
}

func TestAskChecksAllRowsTogether(t *testing.T) {
	dir := day(t, 1, allGood, fine)
	bad := strings.Join(checkColumns, ",") + "\n1,a,," + allGood + "\n1,b,," + strings.Replace(allGood, "works,100", "works,98", 1) + "\n"
	if err := os.WriteFile(filepath.Join(dir, "checks.csv"), []byte(bad), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := askNext(dir, at(ten), used, fine); err == nil {
		t.Error("went on with two different lowest totals")
	}
}

func TestALatePriceIsNotTheLowest(t *testing.T) {
	rows := []check{
		row(func(c *check) { c.Seller, c.Quoted, c.Lowest = 12000, 12000, 0 }),
		row(func(c *check) { c.Letter, c.Lowest, c.CheckedAt = "b", 0, c.AnsweredAt.Add(2*time.Hour) }),
	}
	shareLowest(rows)
	if s := tally(rows[:1], 1); s.Good.String() != "1/1" {
		t.Errorf("a price seen too late set the lowest total: %v", s.Good)
	}
}

func TestLostCheckRowsComeBack(t *testing.T) {
	dir := day(t, 1, noQuote, fine)
	if err := askNext(dir, at(ten), used, fine); err != nil {
		t.Fatal(err)
	}
	fill(t, dir, 1, noQuote) // as if ask had stopped before writing the rows of question 2
	if err := askNext(dir, at(ten), used, fine); err == nil {
		t.Fatal("went on to question 3")
	}
	if checks, _ := os.ReadFile(filepath.Join(dir, "checks.csv")); strings.Count(string(checks), "\n2,") != 2 {
		t.Errorf("question 2 should have two rows:\n%s", checks)
	}
}

func TestAnAnswerAfterMidnightFails(t *testing.T) {
	dir := drawn(t)
	now := testDay.Add(24*time.Hour - time.Minute)
	slow := func(side, prompt string) (reply, error) {
		now = now.Add(2 * time.Minute)
		return fine(side, prompt)
	}
	if err := askNext(dir, func() time.Time { return now }, used, slow); err != nil {
		t.Fatal(err)
	}
	if arms, _ := os.ReadFile(filepath.Join(dir, "arms.csv")); strings.Count(string(arms), ",true,") != 2 {
		t.Errorf("both sides should have failed:\n%s", arms)
	}
}

func TestReport(t *testing.T) {
	dir := day(t, 2, allGood, fine)
	const warning = "Too few prices checked: do not compare"
	all := scored(t, dir)
	if strings.Contains(all, warning) || !strings.Contains(all, "both right 2") || !strings.Contains(all, "$0.25") || !strings.Contains(all, "1.5 min") {
		t.Errorf("all checked:\n%s", all)
	}
	path := filepath.Join(dir, "checks.csv")
	checks, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	some := strings.Replace(string(checks), allGood, "100,unchecked,,unchecked,100,", 1)
	second := filepath.Join(dir, "second.csv")
	if err := os.WriteFile(second, []byte(some), 0o600); err != nil {
		t.Fatal(err)
	}
	both, err := compare(dir, second)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{warning, "give other scores", `1a, trip: "real" and "unchecked"`} {
		if !strings.Contains(both, want) {
			t.Errorf("comparison lacks %q:\n%s", want, both)
		}
	}
	if same, err := compare(dir, path); err != nil || !strings.Contains(same, "give the same scores") {
		t.Errorf("the same checks: %v\n%s", err, same)
	}
	fill(t, dir, 2, strings.Replace(allGood, "T10:10", "T09:10", 1))
	if _, err := scoreDir(dir, ""); err == nil {
		t.Error("a check before the answer was accepted")
	}
	fill(t, dir, 1, allGood)
	if _, err := scoreDir(dir, ""); err == nil {
		t.Error("a question missing from checks.csv was accepted")
	}
}

func TestParseReply(t *testing.T) {
	r, err := parseReply([]byte(`{"is_error":false,"result":"hello","total_cost_usd":0.5,"duration_ms":61000}`))
	if err != nil || r.Text != "hello" || r.Cost != 0.5 || r.Time != 61*time.Second {
		t.Errorf("%+v, %v", r, err)
	}
	for _, bad := range []string{`{"is_error":true,"result":"limit reached"}`, `{"is_error":false,"result":""}`, `no json`} {
		if _, err := parseReply([]byte(bad)); err == nil {
			t.Errorf("%s: accepted", bad)
		}
	}
}
