package main

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

const checkWithin = time.Hour

// noTotal in quoted_eur says that the answer was read and gives no single total.
const noTotal = "no"

// check is one row of checks.csv. Amounts are in cents; 0 means empty. The time
// of the answer comes from arms.csv.
type check struct {
	Question              int
	Letter                string
	AnsweredAt, CheckedAt time.Time
	Quoted                int64
	Trip                  string
	Seller, Lowest        int64
	Link                  string
}

func readChecks(in io.Reader) ([]check, error) {
	table, err := parseTable(in)
	if err != nil {
		return nil, fmt.Errorf("checks.csv: %w", err)
	}
	var out []check
	seen, lowest := map[string]bool{}, map[int]int64{}
	for _, row := range table {
		c, err := parseCheck(row)
		key := fmt.Sprint(c.Question, c.Letter)
		other := lowest[c.Question]
		switch {
		case err != nil:
		case seen[key]:
			err = errors.New("the row is there twice")
		case c.Lowest != 0 && other != 0 && other != c.Lowest:
			err = errors.New("lowest_eur differs between the two answers")
		}
		if err != nil {
			return nil, fmt.Errorf("checks.csv, question %s%s: %w", row["question"], row["letter"], err)
		}
		seen[key] = true
		lowest[c.Question] = max(other, c.Lowest)
		out = append(out, c)
	}
	for _, c := range out {
		if !seen[fmt.Sprint(c.Question, "a")] || !seen[fmt.Sprint(c.Question, "b")] {
			return nil, fmt.Errorf("checks.csv, question %d: one of the two answers is missing", c.Question)
		}
	}
	return out, nil
}

func parseCheck(row map[string]string) (check, error) {
	for _, name := range checkColumns {
		if _, ok := row[name]; !ok {
			return check{}, fmt.Errorf("no column %s", name)
		}
	}
	c := check{Letter: row["letter"], Trip: row["trip"], Link: row["link"]}
	var errs [5]error
	c.Question, errs[0] = strconv.Atoi(row["question"])
	if row["quoted_eur"] != noTotal {
		c.Quoted, errs[1] = cents(row["quoted_eur"])
	}
	c.Seller, errs[2] = cents(row["seller_eur"])
	c.Lowest, errs[3] = cents(row["lowest_eur"])
	if row["checked_at"] != "" {
		c.CheckedAt, errs[4] = time.Parse(time.RFC3339, row["checked_at"])
	}
	if err := errors.Join(errs[:]...); err != nil {
		return c, err
	}
	switch {
	case c.Letter != "a" && c.Letter != "b":
		return c, errors.New("letter must be a or b")
	case row["quoted_eur"] == "":
		return c, fmt.Errorf("not checked yet: quoted_eur is empty (write %q when the answer gives no single total)", noTotal)
	case c.Quoted == 0 && (c.Trip != "" || c.Link != "" || c.Seller != 0 || c.Lowest != 0 || !c.CheckedAt.IsZero()):
		return c, errors.New("without a quoted total the rest must be empty")
	case c.Quoted == 0:
		return c, nil
	case !slices.Contains([]string{"real", "sold_out", "none", "unchecked"}, c.Trip):
		return c, fmt.Errorf("trip is %q, not real, sold_out, none or unchecked", c.Trip)
	case !slices.Contains([]string{"works", "broken", "unchecked"}, c.Link):
		return c, fmt.Errorf("link is %q, not works, broken or unchecked", c.Link)
	case c.Seller != 0 && c.Trip != "real":
		return c, errors.New("only a real trip can have seller_eur")
	case c.Seller != 0 && c.CheckedAt.IsZero():
		return c, errors.New("seller_eur needs checked_at")
	case c.Trip == "sold_out" && c.CheckedAt.IsZero():
		return c, errors.New("sold_out needs checked_at")
	}
	return c, nil
}

// cents reads an amount such as 412, 412.5 or 412.50 without rounding.
func cents(s string) (int64, error) {
	if s == "" {
		return 0, nil
	}
	whole, part, dot := strings.Cut(s, ".")
	if !dot {
		part = "00"
	} else if len(part) == 1 { // spreadsheets drop the last zero
		part += "0"
	}
	n, err := strconv.ParseUint(whole+part, 10, 40)
	if err != nil || n == 0 || whole == "" || len(part) != 2 {
		return 0, fmt.Errorf("%q is not an amount such as 412 or 412.50", s)
	}
	return int64(n), nil // #nosec G115 -- parsed as 40 bits.
}

// priced reports whether the seller's total was seen in time.
func (c check) priced() bool { return c.Seller != 0 && c.inTime() }

func (c check) inTime() bool { return c.CheckedAt.Sub(c.AnsweredAt) <= checkWithin }

// absent reports whether nobody could buy the quoted trip.
func (c check) absent() bool { return c.Trip == "none" || c.Trip == "sold_out" && c.inTime() }

func (c check) right() bool {
	diff := c.Quoted - c.Seller
	return c.priced() && max(diff, -diff)*20 <= c.Seller
}

// shareLowest gives both answers of a question the lowest total seen for it.
func shareLowest(rows []check) {
	lowest := map[int]int64{}
	note := func(question int, amount int64) {
		if old := lowest[question]; amount != 0 && (old == 0 || amount < old) {
			lowest[question] = amount
		}
	}
	for _, c := range rows {
		note(c.Question, c.Lowest)
		if c.priced() {
			note(c.Question, c.Seller)
		}
	}
	for i := range rows {
		rows[i].Lowest = lowest[rows[i].Question]
	}
}

type share struct{ Hits, Of int }

func (s *share) add(hit bool) {
	s.Of++
	if hit {
		s.Hits++
	}
}

func (s share) String() string { return fmt.Sprintf("%d/%d", s.Hits, s.Of) }

// wilson returns the 95% range of a share.
func (s share) wilson() (low, high float64) {
	const z = 1.959964
	n, p := float64(s.Of), float64(s.Hits)/float64(s.Of)
	mid := (p + z*z/(2*n)) / (1 + z*z/n)
	half := z / (1 + z*z/n) * math.Sqrt(p*(1-p)/n+z*z/(4*n*n))
	return max(0, mid-half), min(1, mid+half)
}

func (s share) percent() string {
	if s.Of == 0 {
		return "not available"
	}
	low, high := s.wilson()
	return fmt.Sprintf("%.0f%% (%v), %.0f to %.0f%%", 100*float64(s.Hits)/float64(s.Of), s, 100*low, 100*high)
}

type scores struct {
	Right, RightOfAll, Answered, Real, Good, Link share
}

// unchecked counts the quoted totals that could not be compared.
func (s scores) unchecked() int { return s.Answered.Hits - s.Right.Of }

// tally scores one side. asked is the number of questions it was asked.
func tally(rows []check, asked int) scores {
	s := scores{RightOfAll: share{Of: asked}, Answered: share{Of: asked}}
	for _, c := range rows {
		if c.Quoted == 0 {
			continue
		}
		s.Answered.Hits++
		if c.right() {
			s.RightOfAll.Hits++
		}
		if c.priced() || c.absent() {
			s.Right.add(c.right())
			s.Good.add(c.priced() && c.Seller*10 <= c.Lowest*11)
		}
		if c.Trip != "unchecked" {
			s.Real.add(c.Trip != "none")
		}
		if c.Link != "unchecked" {
			s.Link.add(c.Link == "works")
		}
	}
	return s
}

// side is what one way of asking gave, in the order of the questions.
type side struct {
	rows          []check
	cost, seconds float64
}

// scoreDir scores the checks in checksPath, or the folder's own when it is
// empty.
func scoreDir(dir, checksPath string) (string, error) {
	arms, err := readTable(filepath.Join(dir, "arms.csv"))
	if err != nil {
		return "", err
	}
	drawn, err := readDraw(dir)
	if err != nil {
		return "", err
	}
	used, err := os.ReadFile(filepath.Join(filepath.Clean(dir), "versions.txt")) // #nosec G703 -- the person running this tool names the folder.
	if err != nil {
		return "", err
	}
	if checksPath == "" {
		checksPath = filepath.Join(dir, "checks.csv")
	}
	file, err := os.ReadFile(filepath.Clean(checksPath)) // #nosec G703 -- the person running this tool names the folder.
	if err != nil {
		return "", err
	}
	rows, err := readChecks(bytes.NewReader(file))
	if err != nil {
		return "", err
	}
	checked := map[string]*check{}
	for i, c := range rows {
		checked[fmt.Sprint(c.Question, c.Letter)] = &rows[i]
	}
	sides, failed := map[string]*side{withTrvl: {}, without: {}}, 0
	var order [2][]*check
	if len(arms)%2 != 0 {
		return "", errors.New("arms.csv does not have two rows for every question")
	}
	for i := 0; i < len(arms); i += 2 {
		a, b := arms[i], arms[i+1]
		if n := strconv.Itoa(i/2 + 1); a["question"] != n || b["question"] != n || a["letter"] != "a" || b["letter"] != "b" ||
			a["side"] == b["side"] || sides[a["side"]] == nil || sides[b["side"]] == nil || a["failed"] != b["failed"] {
			return "", fmt.Errorf("arms.csv is damaged at question %s", n)
		}
		if a["failed"] == "true" {
			failed++
			continue
		}
		for _, arm := range []map[string]string{a, b} {
			key := arm["question"] + arm["letter"]
			c := checked[key]
			if c == nil {
				return "", fmt.Errorf("the checks lack question %s", key)
			}
			delete(checked, key)
			usd, errCost := strconv.ParseFloat(arm["cost_usd"], 64)
			sec, errTime := strconv.ParseFloat(arm["seconds"], 64)
			var errAt error
			c.AnsweredAt, errAt = time.Parse(time.RFC3339, arm["answered_at"])
			if err := errors.Join(errCost, errTime, errAt); err != nil {
				return "", fmt.Errorf("arms.csv, question %s: %w", key, err)
			}
			if !c.CheckedAt.IsZero() && c.CheckedAt.Before(c.AnsweredAt) {
				return "", fmt.Errorf("question %s was checked before it was answered", key)
			}
			s, k := sides[arm["side"]], 0
			if arm["side"] == without {
				k = 1
			}
			s.cost, s.seconds, order[k] = s.cost+usd, s.seconds+sec, append(order[k], c)
		}
	}
	if len(checked) > 0 {
		return "", errors.New("the checks have answers that were never asked for")
	}
	shareLowest(rows)
	with, plain := sides[withTrvl], sides[without]
	for i := range order[0] {
		with.rows, plain.rows = append(with.rows, *order[0][i]), append(plain.rows, *order[1][i])
	}
	head := fmt.Sprintf("Day %s; %s.\n\n", drawn[0]["day"], strings.TrimSpace(string(used)))
	if done := len(arms) / 2; done < len(drawn) {
		head += fmt.Sprintf("Not finished: %d of %d questions.\n\n", done, len(drawn))
	}
	return head + report(with, plain, failed), nil
}

// compare scores a second person's checks next to the first and lists every
// cell that differs.
func compare(dir, second string) (string, error) {
	one, err := scoreDir(dir, "")
	if err != nil {
		return "", fmt.Errorf("first person: %w", err)
	}
	two, err := scoreDir(dir, second)
	if err != nil {
		return "", fmt.Errorf("second person: %w", err)
	}
	a, err := readTable(filepath.Join(dir, "checks.csv"))
	if err != nil {
		return "", err
	}
	b, err := readTable(second)
	if err != nil {
		return "", err
	}
	other := map[string]map[string]string{}
	for _, row := range b {
		other[row["question"]+row["letter"]] = row
	}
	out := one
	if one == two {
		out += "\nThe second person's checks give the same scores.\n"
	} else {
		out += "\nThe second person's checks give other scores:\n\n" + two
	}
	for _, row := range a {
		key := row["question"] + row["letter"]
		for _, col := range checkColumns[3:] {
			if row[col] != other[key][col] {
				out += fmt.Sprintf("- %s, %s: %q and %q\n", key, col, row[col], other[key][col])
			}
		}
	}
	return out, nil
}

func report(with, plain *side, failed int) string {
	asked := len(with.rows)
	a, b := tally(with.rows, asked), tally(plain.rows, asked)
	var out strings.Builder
	line := func(format string, args ...any) { fmt.Fprintf(&out, format+"\n", args...) }
	if a.unchecked()*5 > a.Answered.Hits || b.unchecked()*5 > b.Answered.Hits {
		line("Too few prices checked: do not compare.\n")
	}
	line("%d asked both ways, %d failed and left out. This is too small to rank anyone.\n", asked, failed)
	line("| Score | With trvl | Without trvl |\n| --- | --- | --- |")
	for _, r := range []struct {
		name string
		a, b share
	}{
		{"Right price", a.Right, b.Right}, {"Right price, all questions", a.RightOfAll, b.RightOfAll},
		{"Answer rate", a.Answered, b.Answered}, {"Real trip", a.Real, b.Real},
		{"Good price", a.Good, b.Good}, {"Working link", a.Link, b.Link},
	} {
		line("| %s | %s | %s |", r.name, r.a.percent(), r.b.percent())
	}
	line("| Quoted but price not checked | %d | %d |", a.unchecked(), b.unchecked())
	if n := float64(asked); n > 0 {
		line("| Cost per question | $%.2f | $%.2f |", with.cost/n, plain.cost/n)
		line("| Time per question | %.1f min | %.1f min |", with.seconds/n/60, plain.seconds/n/60)
	}
	var both, onlyWith, onlyPlain int
	for i := range with.rows {
		switch w, p := with.rows[i].right(), plain.rows[i].right(); {
		case w && p:
			both++
		case w:
			onlyWith++
		case p:
			onlyPlain++
		}
	}
	line("\nQuestion by question: both right %d, only with trvl %d, only without %d, neither or not checked %d.",
		both, onlyWith, onlyPlain, asked-both-onlyWith-onlyPlain)
	return out.String()
}
