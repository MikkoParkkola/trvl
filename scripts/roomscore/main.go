// Command roomscore scores a program that decides whether two room offers are
// the same room. docs/room-matching.md says what the answers mean and why the
// range is worked out this way.
//
//	go run ./scripts/roomscore truth.csv answers.csv
package main

import (
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

var answerNames = []string{"same", "different", "unsure"}

type result struct {
	table    map[string]map[string]int // true answer, then given answer
	groups   int                       // groups with at least one scored pair
	accuracy float64                   // mean over groups
	low      float64                   // low end of the 95% range
}

func main() {
	if len(os.Args) != 3 {
		fmt.Fprintln(os.Stderr, "usage: roomscore truth.csv answers.csv")
		os.Exit(2)
	}
	r, err := scoreFiles(os.Args[1], os.Args[2])
	if err != nil {
		fmt.Fprintln(os.Stderr, "roomscore:", err)
		os.Exit(1)
	}
	fmt.Print(r)
}

func scoreFiles(truthPath, answersPath string) (result, error) {
	truth, err := os.Open(filepath.Clean(truthPath)) // #nosec G304 G703 -- reading the file named on the command line is this tool's job.
	if err != nil {
		return result{}, err
	}
	defer func() { _ = truth.Close() }()
	answers, err := os.Open(filepath.Clean(answersPath)) // #nosec G304 G703 -- reading the file named on the command line is this tool's job.
	if err != nil {
		return result{}, err
	}
	defer func() { _ = answers.Close() }()
	return score(truth, answers)
}

func score(truthFile, answersFile io.Reader) (result, error) {
	truth, err := readPairs(truthFile, "pair", "answer", "group")
	if err != nil {
		return result{}, fmt.Errorf("truth: %w", err)
	}
	answers, err := readPairs(answersFile, "pair", "answer")
	if err != nil {
		return result{}, fmt.Errorf("answers: %w", err)
	}
	for id := range answers {
		if _, ok := truth[id]; !ok {
			return result{}, fmt.Errorf("answers: pair %q is not in the truth", id)
		}
	}

	r := result{table: map[string]map[string]int{}}
	for _, name := range answerNames {
		r.table[name] = map[string]int{}
	}
	type tally struct{ right, all int }
	perGroup := map[string]tally{}
	for id, row := range truth {
		given, ok := answers[id]
		if !ok {
			return result{}, fmt.Errorf("answers: pair %q is missing", id)
		}
		want, got := row["answer"], given["answer"]
		r.table[want][got]++
		if want == "unsure" {
			continue
		}
		g := perGroup[row["group"]]
		g.all++
		if got == want {
			g.right++
		}
		perGroup[row["group"]] = g
	}
	if len(perGroup) == 0 {
		return result{}, errors.New("truth: no pair with a definite answer to score")
	}
	sum := 0.0
	for _, g := range perGroup {
		sum += float64(g.right) / float64(g.all)
	}
	r.groups = len(perGroup)
	r.accuracy = sum / float64(r.groups)
	r.low = lowEnd(r.accuracy, r.groups)
	return r, nil
}

// readPairs reads the named columns, keyed by pair.
func readPairs(in io.Reader, columns ...string) (map[string]map[string]string, error) {
	rows, err := csv.NewReader(in).ReadAll()
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, errors.New("the file is empty")
	}
	out := map[string]map[string]string{}
	for _, cells := range rows[1:] {
		row := map[string]string{}
		for _, name := range columns {
			i := slices.Index(rows[0], name)
			if i < 0 {
				return nil, fmt.Errorf("no column %q", name)
			}
			if row[name] = strings.TrimSpace(cells[i]); row[name] == "" {
				return nil, fmt.Errorf("a row has no %s", name)
			}
		}
		if !slices.Contains(answerNames, row["answer"]) {
			return nil, fmt.Errorf("pair %q: unknown answer %q", row["pair"], row["answer"])
		}
		if _, ok := out[row["pair"]]; ok {
			return nil, fmt.Errorf("pair %q is listed twice", row["pair"])
		}
		out[row["pair"]] = row
	}
	return out, nil
}

// lowEnd is the low end of a two-sided 95% range for the true mean, given the
// mean of n independent scores between 0 and 1. It is the Chernoff-Hoeffding
// bound: a true mean of p gives a sample mean this high with a chance of at
// most exp(-n * distance(mean, p)). It holds for scores that are not just 0 or
// 1, where the exact binomial range does not.
func lowEnd(mean float64, n int) float64 {
	limit := math.Log(40) / float64(n) // one time in forty
	lo, hi := 0.0, mean
	for range 60 {
		if mid := (lo + hi) / 2; distance(mean, mid) > limit {
			lo = mid
		} else {
			hi = mid
		}
	}
	return lo
}

// distance is the Kullback-Leibler distance between two yes/no chances.
func distance(a, b float64) float64 {
	d := 0.0
	if a > 0 {
		d += a * math.Log(a/b)
	}
	if a < 1 {
		d += (1 - a) * math.Log((1-a)/(1-b))
	}
	return d
}

func (r result) wrongJoins() int  { return r.table["different"]["same"] }
func (r result) missedJoins() int { return r.table["same"]["different"] }
func (r result) notSure() int     { return r.table["same"]["unsure"] + r.table["different"]["unsure"] }

// count is the number of pairs with this true answer.
func (r result) count(truth string) int {
	t := r.table[truth]
	return t["same"] + t["different"] + t["unsure"]
}

func (r result) scored() int { return r.count("same") + r.count("different") }

func (r result) String() string {
	var b strings.Builder
	fmt.Fprintf(&b, "%-16s%10s%10s%10s\n", "truth \\ given", "same", "different", "unsure")
	for _, truth := range answerNames {
		t := r.table[truth]
		fmt.Fprintf(&b, "%-16s%10d%10d%10d\n", truth, t["same"], t["different"], t["unsure"])
	}
	fmt.Fprintf(&b, "\nwrong joins   %d of %d different pairs\nmissed joins  %d of %d same pairs\nnot sure      %d\n",
		r.wrongJoins(), r.count("different"), r.missedJoins(), r.count("same"), r.notSure())
	fmt.Fprintf(&b, "accuracy      %.1f%% (%d pairs in %d groups)\n", 100*r.accuracy, r.scored(), r.groups)
	// Rounded down: a low end must not be shown higher than it is.
	fmt.Fprintf(&b, "low end       %.1f%% with 95%% confidence, only if the groups were drawn at random\n", math.Floor(1000*r.low)/10)
	return b.String()
}
