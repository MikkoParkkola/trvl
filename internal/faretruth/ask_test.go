package faretruth

import (
	"slices"
	"strings"
	"testing"
	"time"
)

func askDay(search string) *Day {
	var tickets []Ticket
	for day := range 20 {
		date := time.Date(2022, 5, 1+day, 12, 0, 0, 0, time.UTC)
		for _, pair := range [][2]string{{"BOS", "ATL"}, {"ATL", "BOS"}, {"BOS", "LAX"}, {"LAX", "BOS"}} {
			tickets = append(tickets, Ticket{
				From: pair[0], To: pair[1], Date: date.Format(time.DateOnly),
				Dep: date.Unix(), Arr: date.Unix() + 7200, Cents: 10000 + int64(day),
			})
		}
	}
	return NewDay(search, tickets)
}

func TestAsk(t *testing.T) {
	t.Parallel()
	days := []*Day{askDay("2022-04-20"), askDay("2022-04-21")}
	got, err := Ask(days, 7, 40)
	if err != nil {
		t.Fatal(err)
	}
	again, _ := Ask(days, 7, 40)
	other, _ := Ask(days, 8, 40)
	if !slices.Equal(got, again) || slices.Equal(got, other) {
		t.Error("the same seed must give the same questions, another seed others")
	}
	returns, seen := 0, map[Question]bool{}
	perDay := map[string]int{}
	for _, q := range got {
		perDay[q.Search]++
		if seen[q] {
			t.Errorf("asked twice: %v", q)
		}
		seen[q] = true
		if _, ok := days[0].Exact(q); !ok {
			t.Errorf("no recorded price: %v", q)
		}
		if q.Return != "" {
			returns++
		}
	}
	if returns != 20 || perDay["2022-04-20"] != 20 {
		t.Errorf("%d returns, days %v; want half of each", returns, perDay)
	}
	if _, err := Ask(days, 7, 500); err == nil {
		t.Error("more questions than the days hold must be an error")
	}
	if _, err := Ask(nil, 7, 1); err == nil {
		t.Error("no days must be an error")
	}
}

func TestReport(t *testing.T) {
	t.Parallel()
	day := askDay("2022-04-20")
	q := Question{Search: day.Search, From: "BOS", To: "ATL", Depart: "2022-05-10"}
	exact, _ := day.Exact(q)
	best, _ := day.Best(q, ScopeTogether)
	got := Report(map[string]*Day{day.Search: day}, []Offer{
		{Question: q, Status: Answered, Trip: best, Units: 8, Shown: 100.06},
		{Question: q, Status: Answered, Trip: exact, Units: 8, Shown: 150},
		{Question: q, Status: Unanswered, Units: 8},
	})
	for _, want := range []string{"all", "one way", "33.3% (1 of 3)", "24 searches, 8.0 a question", "1 shown totals differ"} {
		if !strings.Contains(got, want) {
			t.Errorf("report lacks %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "return ") {
		t.Errorf("no return was asked:\n%s", got)
	}
}

func TestScore_OfferMustBeRecorded(t *testing.T) {
	t.Parallel()
	day := askDay("2022-04-20")
	q := Question{Search: day.Search, From: "BOS", To: "ATL", Depart: "2022-05-10"}
	made, _ := day.Best(q, ScopeTogether)
	made.Out = []Ticket{made.Out[0]}
	made.Out[0].Cents = 1
	for s, r := range Score(map[string]*Day{day.Search: day}, []Offer{{Question: q, Status: Answered, Trip: made}}) {
		if r.Outside != 1 || r.Found != 0 {
			t.Errorf("scope %v: an offer that is not in the record was scored %+v", s, r)
		}
	}
}

func TestScore_ChangeMustBeFlownInOrder(t *testing.T) {
	t.Parallel()
	first, second := ticket("JFK", "ORD", 10, 8, 10, 10000), ticket("ORD", "LAX", 10, 14, 17, 10000)
	day := NewDay("2022-04-20", []Ticket{first, second})
	q := Question{Search: day.Search, From: "JFK", To: "LAX", Depart: date(10)}
	for _, tt := range []struct {
		out   []Ticket
		found int
	}{{[]Ticket{first, second}, 1}, {[]Ticket{second, first}, 0}} {
		r := Score(map[string]*Day{day.Search: day}, []Offer{{Question: q, Status: Answered, Trip: Trip{Out: tt.out}}})[ScopeAll]
		if r.Found != tt.found || r.Outside != 1-tt.found {
			t.Errorf("%v scored %+v, want found %d", tt.out, r, tt.found)
		}
	}
}
