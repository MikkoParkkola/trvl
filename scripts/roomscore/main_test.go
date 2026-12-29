package main

import (
	"fmt"
	"math"
	"strings"
	"testing"
)

const truthHead = "pair,group,answer\n"

func mustScore(t *testing.T, truth, answers string) result {
	t.Helper()
	r, err := score(strings.NewReader(truth), strings.NewReader(answers))
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestScoreCountsEachKindOfMistake(t *testing.T) {
	truth := truthHead + "1,a,same\n2,a,different\n3,b,same\n4,b,same\n5,c,unsure\n"
	answers := "pair,answer\n5,same\n4,same\n3,unsure\n2,same\n1,different\n"
	r := mustScore(t, truth, answers)
	if r.wrongJoins() != 1 || r.missedJoins() != 1 || r.notSure() != 1 {
		t.Errorf("wrong %d, missed %d, not sure %d; want 1 each", r.wrongJoins(), r.missedJoins(), r.notSure())
	}
	if r.scored() != 4 || r.groups != 2 {
		t.Errorf("scored %d in %d groups, want 4 in 2: the unsure pair must stay out", r.scored(), r.groups)
	}
	if got := r.table["unsure"]["same"]; got != 1 {
		t.Errorf("joins made where the truth is unsure = %d, want 1", got)
	}
}

// Nine right answers in one hotel must not hide a wrong one in another.
func TestAccuracyCountsEachGroupOnce(t *testing.T) {
	truth, answers := truthHead, "pair,answer\n"
	for i := range 9 {
		truth += fmt.Sprintf("a%d,a,same\n", i)
		answers += fmt.Sprintf("a%d,same\n", i)
	}
	r := mustScore(t, truth+"b,b,different\n", answers+"b,same\n")
	if r.accuracy != 0.5 {
		t.Errorf("accuracy = %v, want 0.5", r.accuracy)
	}
}

func TestLowEnd(t *testing.T) {
	// With no mistakes the bound is 0.025^(1/n), the same as the exact range.
	for _, c := range []struct {
		mean float64
		n    int
		want float64
	}{{0, 5, 0}, {1, 1, 0.025}, {1, 71, 0.94937}, {1, 72, 0.95006}} {
		if got := lowEnd(c.mean, c.n); math.IsNaN(got) || math.Abs(got-c.want) > 1e-4 {
			t.Errorf("lowEnd(%v, %d) = %.5f, want %.5f", c.mean, c.n, got, c.want)
		}
	}
	// The exact 95% range for 8 right of 10 starts at 0.4439; a bound that also
	// holds for part scores must not be above it, nor far below.
	if got := lowEnd(0.8, 10); math.IsNaN(got) || got > 0.4439 || got < 0.35 {
		t.Errorf("lowEnd(0.8, 10) = %.4f, want 0.35 to 0.4439", got)
	}
}

// Many pairs from few hotels are little proof, however many are right.
func TestLowEndRestsOnGroupsNotPairs(t *testing.T) {
	truth, answers := truthHead, "pair,answer\n"
	for i := range 100 {
		truth += fmt.Sprintf("%d,g%d,same\n", i, i%2)
		answers += fmt.Sprintf("%d,same\n", i)
	}
	if r := mustScore(t, truth, answers); r.accuracy != 1 || r.low != lowEnd(1, 2) {
		t.Errorf("accuracy %v with low end %v, want 1 with %v for two hotels", r.accuracy, r.low, lowEnd(1, 2))
	}
	// One of the hundred wrong: that hotel scores 49 of 50.
	answers = strings.Replace(answers, "\n0,same", "\n0,unsure", 1)
	if r := mustScore(t, truth, answers); r.low != lowEnd(0.99, 2) {
		t.Errorf("low end %v with one mistake, want %v", r.low, lowEnd(0.99, 2))
	}
}

func TestScoreRefusesBadInput(t *testing.T) {
	good := "pair,answer\n1,same\n"
	for name, c := range map[string]struct{ truth, answers, want string }{
		"empty":               {"", good, "truth"},
		"no pairs":            {truthHead, "pair,answer\n", "no pair"},
		"only unsure":         {truthHead + "1,a,unsure\n", good, "no pair"},
		"missing column":      {"pair,answer\n1,same\n", good, "group"},
		"empty group":         {truthHead + "1,,same\n", good, "group"},
		"unknown true answer": {truthHead + "1,a,maybe\n", good, "maybe"},
		"unknown answer":      {truthHead + "1,a,same\n", "pair,answer\n1,Yes\n", "Yes"},
		"pair not answered":   {truthHead + "1,a,same\n2,a,same\n", good, "2"},
		"pair not in truth":   {truthHead + "1,a,same\n", good + "9,same\n", "9"},
		"repeated in truth":   {truthHead + "1,a,same\n1,a,different\n", good, "twice"},
		"repeated in answers": {truthHead + "1,a,same\n", good + "1,different\n", "twice"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := score(strings.NewReader(c.truth), strings.NewReader(c.answers))
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Errorf("error = %v, want one that mentions %q", err, c.want)
			}
		})
	}
}

func TestReportNeverRoundsTheLowEndUp(t *testing.T) {
	r := result{accuracy: 1, low: 0.99996, groups: 1}
	if out := r.String(); !strings.Contains(out, "low end       99.9%") {
		t.Errorf("the low end 99.996%% must read 99.9%%:\n%s", out)
	}
}

func TestReportShowsTheNumbers(t *testing.T) {
	r := mustScore(t, truthHead+"1,a,same\n2,b,different\n", "pair,answer\n1,same\n2,same\n")
	out := r.String()
	for _, want := range []string{"wrong joins   1 of 1 different", "missed joins  0 of 1 same", "not sure      0", "accuracy      50.0%", "2 groups", "only if the groups were drawn at random"} {
		if !strings.Contains(out, want) {
			t.Errorf("report lacks %q:\n%s", want, out)
		}
	}
}
