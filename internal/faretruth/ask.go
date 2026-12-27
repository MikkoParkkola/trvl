package faretruth

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"time"
)

// Ask draws n questions from the days with a seed: half one way, half with 2 to
// 14 nights, spread over the days. Airports and dates are drawn evenly from what
// the day holds, and only trips with a recorded price on the asked days are kept.
func Ask(days []*Day, seed uint64, n int) ([]Question, error) {
	draw := rand.New(rand.NewPCG(seed, 0)) // #nosec G404 -- repeatable on purpose, guards nothing
	var questions []Question
	taken := map[Question]bool{}
	dates := make([][]string, len(days))
	for i, day := range days {
		if dates[i] = day.dates(); len(dates[i]) == 0 {
			return nil, fmt.Errorf("day %s holds no tickets", day.Search)
		}
	}
	for tries := 0; len(questions) < n; tries++ {
		if len(days) == 0 || tries > 200*n {
			return nil, fmt.Errorf("the days hold only %d of %d questions", len(questions), n)
		}
		i := len(questions)
		which := i / 2 % len(days) // a one-way and a return question, then the next day
		day := days[which]
		q := Question{
			Search: day.Search,
			From:   day.places[draw.IntN(len(day.places))],
			To:     day.places[draw.IntN(len(day.places))],
			Depart: dates[which][draw.IntN(len(dates[which]))],
		}
		if i%2 == 1 {
			depart, err := time.Parse(time.DateOnly, q.Depart)
			if err != nil {
				return nil, err
			}
			q.Return = depart.AddDate(0, 0, 2+draw.IntN(13)).Format(time.DateOnly)
		}
		if _, ok := day.Exact(q); ok && !taken[q] {
			taken[q] = true
			questions = append(questions, q)
		}
	}
	return questions, nil
}

func (d *Day) dates() []string {
	var dates []string
	for key := range d.byDate {
		dates = append(dates, key[2])
	}
	slices.Sort(dates)
	return slices.Compact(dates)
}
