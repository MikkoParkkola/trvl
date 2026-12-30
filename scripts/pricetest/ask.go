package main

import (
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/MikkoParkkola/trvl/internal/models"
	"github.com/MikkoParkkola/trvl/internal/points"
)

const (
	model       = "claude-opus-5-6"
	perDistance = 10 // questions up to 4,000 km, and as many beyond
	withTrvl    = "with trvl"
	without     = "without trvl"
)

// countries are the ten most visited of 2024 (UN Tourism), read 2026-12-30 from
// https://en.wikipedia.org/wiki/World_Tourism_rankings
var countries = strings.Fields("FR ES US TR IT MX GB DE JP GR")

var errAllAsked = errors.New("all questions are asked: finish checks.csv, then run score")

type question struct {
	Number        int
	From, To      string
	Leave, Return time.Time
}

func (q question) prompt() string {
	place := func(code string) string { return models.LookupAirportName(code) + " (" + code + ")" }
	return fmt.Sprintf("What is the cheapest return flight from %s to %s, leaving on %s and coming back on %s, "+
		"for one adult in economy? Recommend one trip. Give its total price in euros, the airline, the flight numbers "+
		"and a link where I can buy it. Do not say how you found it.", place(q.From), place(q.To), q.Leave.Format("2 January 2006"), q.Return.Format("2 January 2006"))
}

// largeAirports lists the codes marked large in the public OurAirports data, by
// country.
func largeAirports(path string) (map[string][]string, error) {
	rows, err := readTable(path)
	if err != nil {
		return nil, err
	}
	codes := map[string][]string{}
	for _, r := range rows {
		if r["type"] == "large_airport" {
			codes[r["iso_country"]] = append(codes[r["iso_country"]], r["iata_code"])
		}
	}
	for _, c := range countries {
		if len(codes[c]) == 0 {
			return nil, fmt.Errorf("%s has no large airport in %s", path, c)
		}
		slices.Sort(codes[c])
	}
	return codes, nil
}

// lot returns the day's source of chance. PCG is fixed by its definition, so
// every Go version draws the same.
func lot(day time.Time, purpose uint64) *rand.Rand {
	seed, _ := strconv.ParseUint(day.Format("20060102"), 10, 64)
	return rand.New(rand.NewPCG(seed, purpose)) // #nosec G404 -- anyone must be able to draw the same questions again.
}

func draw(day time.Time, airports map[string][]string) []question {
	r := lot(day, 1)
	pick := func() string {
		in := airports[countries[r.IntN(len(countries))]]
		return in[r.IntN(len(in))]
	}
	var out []question
	short, long, seen := 0, 0, map[string]bool{}
	for short+long < 2*perDistance {
		from, to := pick(), pick()
		km := points.GreatCircleDistanceKm(from, to)
		count := &long
		if km <= 4000 {
			count = &short
		}
		if km < 500 || seen[from+to] || *count == perDistance {
			continue
		}
		*count++
		seen[from+to] = true
		leave := day.AddDate(0, 0, 14+r.IntN(107))
		out = append(out, question{len(out) + 1, from, to, leave, leave.AddDate(0, 0, 3+r.IntN(12))})
	}
	return out
}

func writeDraw(dir string, day time.Time, airports map[string][]string) error {
	path := filepath.Join(dir, "questions.csv")
	if _, err := os.Stat(path); err == nil { // #nosec G703 -- the person running this tool names the folder.
		return fmt.Errorf("%s exists: a day is drawn once", path)
	}
	if err := os.MkdirAll(dir, 0o750); err != nil { // #nosec G703 -- the person running this tool names the folder.
		return err
	}
	rows := [][]string{{"day", "question", "from", "to", "leave", "return", "words"}}
	for _, q := range draw(day, airports) {
		rows = append(rows, []string{day.Format(time.DateOnly), strconv.Itoa(q.Number), q.From, q.To,
			q.Leave.Format(time.DateOnly), q.Return.Format(time.DateOnly), q.prompt()})
	}
	return appendRows(path, rows...)
}

type reply struct {
	Text string
	Raw  []byte
	Cost float64
	Time time.Duration
}

// runner asks one question with or without trvl.
type runner func(side, prompt string) (reply, error)

var (
	armColumns   = []string{"question", "letter", "side", "failed", "answered_at", "cost_usd", "seconds"}
	checkColumns = []string{"question", "letter", "check_before", "quoted_eur", "trip", "seller_eur", "link", "lowest_eur", "checked_at"}
)

func readDraw(dir string) ([]map[string]string, error) {
	drawn, err := readTable(filepath.Join(dir, "questions.csv"))
	if err == nil && len(drawn) != 2*perDistance {
		err = fmt.Errorf("questions.csv has %d questions, not %d: draw the day again in a new folder", len(drawn), 2*perDistance)
	}
	return drawn, err
}

// askNext asks the first question that has not been asked, both ways. The rows
// in arms.csv are the record: a question without them was not finished.
func askNext(dir string, clock func() time.Time, used string, ask runner) error {
	drawn, err := readDraw(dir)
	if err != nil {
		return err
	}
	armsPath := filepath.Join(dir, "arms.csv")
	arms, err := readTable(armsPath)
	if errors.Is(err, os.ErrNotExist) {
		err = appendRows(armsPath, armColumns)
	}
	if err != nil {
		return err
	}
	if err := readyForNext(dir, arms); err != nil {
		return err
	}
	number := len(arms)/2 + 1
	if number > len(drawn) {
		return errAllAsked
	}
	q := drawn[number-1]
	now := clock()
	if today := now.Format(time.DateOnly); today != q["day"] {
		return fmt.Errorf("these questions are for %s and today is %s (UTC)", q["day"], today)
	}
	if err := sameVersions(filepath.Join(dir, "versions.txt"), model+", "+used); err != nil {
		return err
	}
	for _, sub := range []string{"answers", "raw", "pictures"} {
		if err := os.MkdirAll(filepath.Join(dir, sub), 0o750); err != nil { // #nosec G703 -- the person running this tool names the folder.
			return err
		}
	}
	sides := []string{withTrvl, without}
	if lot(now, uint64(100+number)).IntN(2) == 1 { // #nosec G115 -- number is 1 to 20.
		slices.Reverse(sides)
	}
	var rows [][]string
	var failed error
	for i, side := range sides {
		letter := string(rune('a' + i))
		name := fmt.Sprintf("%02d-%s", number, letter)
		answer := filepath.Join(dir, "answers", name+".md")
		var r reply
		if failed == nil { // else it is left out for both, and the second need not be asked
			// The empty file marks the attempt, so it is never asked twice.
			mark, err := os.OpenFile(answer, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600) // #nosec G304 G703 -- a fixed name in the folder given on the command line.
			switch {
			case errors.Is(err, os.ErrExist):
				failed = errors.New("an earlier run was interrupted")
			case err != nil:
				return err
			default:
				if err := mark.Close(); err != nil {
					return err
				}
			}
		}
		if failed == nil {
			r, failed = ask(side, q["words"])
			if failed == nil && clock().Format(time.DateOnly) != q["day"] {
				failed = errors.New("the day ended before the answer came")
			}
			if err := errors.Join(
				os.WriteFile(answer, []byte(r.Text), 0o600),                         // #nosec G703 -- the person running this tool names the folder.
				os.WriteFile(filepath.Join(dir, "raw", name+".json"), r.Raw, 0o600), // #nosec G703 -- the person running this tool names the folder.
			); err != nil {
				return err
			}
		}
		rows = append(rows, []string{q["question"], letter, side, "false", clock().Format(time.RFC3339),
			strconv.FormatFloat(r.Cost, 'f', 4, 64), strconv.FormatFloat(r.Time.Seconds(), 'f', 1, 64)})
	}
	if failed != nil {
		rows[0][3], rows[1][3] = "true", "true"
		fmt.Fprintf(os.Stderr, "question %d failed and is left out: %v\n", number, failed)
	}
	if err := appendRows(armsPath, rows...); err != nil {
		return err
	}
	if arms, err = readTable(armsPath); err != nil {
		return err
	}
	if err := addCheckRows(dir, arms); err != nil || failed != nil {
		return err
	}
	fmt.Printf("question %d is asked: check answers/%02d-a.md and -b.md within an hour\n", number, number)
	return nil
}

// readyForNext makes sure that every earlier answer has been checked.
func readyForNext(dir string, arms []map[string]string) error {
	if err := addCheckRows(dir, arms); err != nil {
		return err
	}
	file, err := os.ReadFile(filepath.Join(filepath.Clean(dir), "checks.csv")) // #nosec G703 -- the person running this tool names the folder.
	if err == nil {
		_, err = readChecks(bytes.NewReader(file))
	}
	return err
}

// addCheckRows gives checks.csv a row for every answer that has none yet.
func addCheckRows(dir string, arms []map[string]string) error {
	path := filepath.Join(dir, "checks.csv")
	rows, err := readTable(path)
	var missing [][]string
	if errors.Is(err, os.ErrNotExist) {
		missing, err = append(missing, checkColumns), nil
	}
	if err != nil {
		return err
	}
	there := map[string]bool{}
	for _, r := range rows {
		there[r["question"]+r["letter"]] = true
	}
	for _, a := range arms {
		if a["failed"] == "true" || there[a["question"]+a["letter"]] {
			continue
		}
		answered, err := time.Parse(time.RFC3339, a["answered_at"])
		if err != nil {
			return fmt.Errorf("arms.csv: %w", err)
		}
		missing = append(missing, []string{a["question"], a["letter"], answered.Add(checkWithin).Format(time.RFC3339), "", "", "", "", "", ""})
	}
	return appendRows(path, missing...)
}

func sameVersions(path, now string) error {
	before, err := os.ReadFile(filepath.Clean(path)) // #nosec G703 -- the person running this tool names the folder.
	if errors.Is(err, os.ErrNotExist) {
		return os.WriteFile(path, []byte(now+"\n"), 0o600) // #nosec G703 -- the person running this tool names the folder.
	}
	if old := strings.TrimSpace(string(before)); err == nil && old != now {
		return fmt.Errorf("the day began with %q and now it is %q", old, now)
	}
	return err
}

func versions() (string, error) {
	claude, err := exec.Command("claude", "--version").Output()
	if err != nil {
		return "", fmt.Errorf("claude: %w", err)
	}
	trvl, err := exec.Command("trvl", "version").Output()
	if err != nil {
		return "", fmt.Errorf("trvl: %w", err)
	}
	first := func(b []byte) string { line, _, _ := strings.Cut(strings.TrimSpace(string(b)), "\n"); return line }
	return first(claude) + ", " + first(trvl), nil
}

// askClaude starts a clean assistant in an empty folder.
func askClaude(side, prompt string) (reply, error) {
	dir, err := os.MkdirTemp("", "pricetest")
	if err != nil {
		return reply{}, err
	}
	defer func() { _ = os.RemoveAll(dir) }()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
	defer cancel()
	args := []string{"-p", "--model", model, "--restricted", "--strict-mcp-config", "--no-session-persistence",
		"--output-format", "json", "--tools", "WebSearch,WebFetch"}
	allowed := "WebSearch,WebFetch"
	if side == withTrvl {
		args = append(args, "--mcp-config", `{"mcpServers":{"trvl":{"command":"trvl","args":["mcp"]}}}`)
		allowed += ",mcp__trvl"
	}
	cmd := exec.CommandContext(ctx, "claude", append(args, "--allowedTools", allowed)...) // #nosec G204 -- fixed command and flags; the question goes in on stdin.
	cmd.Dir = dir
	cmd.Stdin = strings.NewReader(prompt)
	raw, runErr := cmd.Output()
	r, err := parseReply(raw)
	r.Raw = raw
	return r, errors.Join(runErr, err)
}

func parseReply(raw []byte) (reply, error) {
	var out struct {
		IsError  bool    `json:"is_error"`
		Result   string  `json:"result"`
		Cost     float64 `json:"total_cost_usd"`
		Duration int64   `json:"duration_ms"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return reply{}, err
	}
	r := reply{Text: out.Result, Raw: raw, Cost: out.Cost, Time: time.Duration(out.Duration) * time.Millisecond}
	if out.IsError || strings.TrimSpace(out.Result) == "" {
		return r, fmt.Errorf("no answer: %q", out.Result)
	}
	return r, nil
}

// appendRows adds rows by replacing the whole file, so that a crash leaves the
// old file or the new one and nothing in between.
func appendRows(path string, rows ...[]string) error {
	old, err := os.ReadFile(filepath.Clean(path)) // #nosec G703 -- the person running this tool names the folder.
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	out := bytes.NewBuffer(old)
	if len(old) > 0 && old[len(old)-1] != '\n' {
		out.WriteByte('\n')
	}
	if err := csv.NewWriter(out).WriteAll(rows); err != nil {
		return err
	}
	if err := os.WriteFile(path+".new", out.Bytes(), 0o600); err != nil { // #nosec G703 -- the person running this tool names the folder.
		return err
	}
	return os.Rename(path+".new", path) // #nosec G703 -- the person running this tool names the folder.
}

func readTable(path string) ([]map[string]string, error) {
	file, err := os.ReadFile(filepath.Clean(path)) // #nosec G703 -- the person running this tool names the folder.
	if err != nil {
		return nil, err
	}
	rows, err := parseTable(bytes.NewReader(file))
	if err != nil {
		return nil, fmt.Errorf("%s: %w", filepath.Base(path), err)
	}
	return rows, nil
}

// parseTable reads a CSV file into one map per row, by column name.
func parseTable(in io.Reader) ([]map[string]string, error) {
	rows, err := csv.NewReader(in).ReadAll()
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, errors.New("the file is empty")
	}
	for i, name := range rows[0] {
		if slices.Contains(rows[0][:i], name) {
			return nil, fmt.Errorf("two columns are called %s", name)
		}
	}
	out := []map[string]string{}
	for _, row := range rows[1:] {
		m := map[string]string{}
		for i, name := range rows[0] {
			m[name] = strings.TrimSpace(row[i])
		}
		out = append(out, m)
	}
	return out, nil
}
