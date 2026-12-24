package ground

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/MikkoParkkola/trvl/internal/models"
)

// TestBaolauCleansTheAnswerWhereItEnters pins the trust boundary: labels lose
// control characters and are bounded, a bad currency is dropped, an unknown
// leg mode or an unreadable time drops the departure, and a check time in the
// future does not count as fresh.
func TestBaolauCleansTheAnswerWhereItEnters(t *testing.T) {
	d := baolauTestDate
	ans := bm{
		"currency": "us\x1bD",
		"page_url": baolauTestPageURL,
		"departures": []bm{
			baolauDeparture("ok", d+" 05:30", d+" 08:10", 160, 7, "2026-12-22T10:00:00+07:00", "",
				baolauLeg("bus", "Bad\x1b[31m Op "+strings.Repeat("x", 400), "From\x07", "To", d+" 05:30", d+" 08:10", 160)),
			baolauDeparture("future", d+" 09:00", d+" 11:00", 120, 7, "2027-06-01T10:00:00+07:00", "",
				baolauLeg("train", "Rail", "A", "B", d+" 09:00", d+" 11:00", 120)),
			baolauDeparture("odd-mode", d+" 12:00", d+" 13:00", 60, 7, "2026-12-22T10:00:00+07:00", "",
				baolauLeg("flight", "Air", "A", "B", d+" 12:00", d+" 13:00", 60)),
			baolauDeparture("bad-time", "noon", d+" 13:00", 60, 7, "2026-12-22T10:00:00+07:00", "",
				baolauLeg("bus", "Bus", "A", "B", "noon", d+" 13:00", 60)),
		},
	}
	raw, _ := json.Marshal(ans)
	var a baolauAnswer
	if err := json.Unmarshal(raw, &a); err != nil {
		t.Fatal(err)
	}
	baolauClean(&a, baolauTestNow)
	if a.Currency != "" {
		t.Errorf("currency %q kept; only three capital letters pass", a.Currency)
	}
	if len(a.Departures) != 2 {
		t.Fatalf("kept %d departures, want 2 (unknown mode and unreadable time dropped)", len(a.Departures))
	}
	l := a.Departures[0].Legs[0]
	if strings.ContainsAny(l.Operator+l.From, "\x1b\x07") || len(l.Operator) > 256 {
		t.Errorf("labels not cleaned or bounded: %q %q", l.Operator, l.From)
	}
	if a.Departures[1].PricesCheckedAt != "" {
		t.Errorf("a future check time must not count as fresh, kept %q", a.Departures[1].PricesCheckedAt)
	}
}

func TestBaolauAnswerWithoutADeparturesListIsAnError(t *testing.T) {
	f := &baolauFake{answer: []byte(`{"currency":"USD","page_url":"` + baolauTestPageURL + `"}`)}
	useBaolauFake(t, f)
	_, err := baolauSearch(context.Background(), "")
	var nd *baolauNoData
	if err == nil || errors.As(err, &nd) {
		t.Fatalf("err = %v, want a failure, not an empty day", err)
	}
}

// TestBaolauRefusalWordsAcrossALineBreakAndARetryAfterStartThePause pins two
// refusal shapes: the limit words split by a line break, and a tool error
// without limit words that carries Retry-After. Both start the pause.
func TestBaolauRefusalWordsAcrossALineBreakAndARetryAfterStartThePause(t *testing.T) {
	for name, f := range map[string]*baolauFake{
		"line break":    {toolErr: "Too\nmany requests"},
		"retry-after":   {toolErr: "Please wait", retry: "600"},
		"retry-after 0": {toolErr: "Please wait", retry: "0"},
	} {
		useBaolauFake(t, f)
		if _, err := baolauSearch(context.Background(), ""); !errors.Is(err, models.ErrRateLimited) {
			t.Errorf("%s: err = %v, want ErrRateLimited", name, err)
		}
		if _, _ = baolauSearch(context.Background(), ""); f.count() != 1 {
			t.Errorf("%s: a request went out during the pause (%d)", name, f.count())
		}
	}
}

func TestBaolauToolErrorRefusalHonoursRetryAfter(t *testing.T) {
	f := &baolauFake{toolErr: "Too many requests, quota used", retry: "1800"}
	useBaolauFake(t, f)
	if _, err := baolauSearch(context.Background(), ""); !errors.Is(err, models.ErrRateLimited) {
		t.Fatalf("err = %v, want ErrRateLimited", err)
	}
	now := baolauTestNow.Add(29 * time.Minute)
	baolauNow = func() time.Time { return now }
	_, _ = baolauSearch(context.Background(), "")
	if f.count() != 1 {
		t.Errorf("a request went out 29 min into a 30 min Retry-After (%d)", f.count())
	}
}
