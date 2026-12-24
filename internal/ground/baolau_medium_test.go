package ground

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/models"
)

func baolauAnswerFrom(t *testing.T, ans bm) *baolauAnswer {
	t.Helper()
	raw, _ := json.Marshal(ans)
	var a baolauAnswer
	if err := json.Unmarshal(raw, &a); err != nil {
		t.Fatal(err)
	}
	return &a
}

// An answer whose departures trvl could not read is a failed check, not an
// empty day: the row must not read "nothing on file".
func TestBaolauUnreadableDeparturesAreAFailedCheck(t *testing.T) {
	d := baolauTestDate
	raw, _ := json.Marshal(bm{"currency": "USD", "page_url": baolauTestPageURL, "departures": []bm{
		baolauDeparture("bad", "noon", d+" 13:00", 60, 7, "2026-12-22T10:00:00+07:00", "",
			baolauLeg("bus", "Bus", "A", "B", "noon", d+" 13:00", 60)),
	}})
	f := &baolauFake{answer: raw}
	useBaolauFake(t, f)
	_, err := baolauSearch(context.Background(), "")
	var nd *baolauNoData
	if err == nil || errors.As(err, &nd) || !strings.Contains(err.Error(), "could not read") {
		t.Fatalf("err = %v, want a failed check saying trvl could not read the departures", err)
	}
	results := make(chan providerResult, 1)
	results <- providerResult{name: "baolau", err: err}
	close(results)
	_, failures, statuses := collectGroundResults(results)
	if len(failures) != 1 || statuses[0].Status == models.StatusCheckedNoHit {
		t.Errorf("row = %+v, want a failure, not checked_no_hit", statuses[0])
	}
}

// Only part of the list came back and none of it was a ground departure: the
// hint must say only part was returned, not that nothing is on file.
func TestBaolauPartialListWithNoGroundDepartureSaysSo(t *testing.T) {
	d := baolauTestDate
	a := baolauAnswerFrom(t, bm{"currency": "USD", "page_url": baolauTestPageURL,
		"note": "Showing 25 of 51 departures, spread over the day.",
		"departures": []bm{baolauDeparture("air", d+" 10:00", d+" 10:50", 50, 40, "2026-12-22T10:00:00+07:00", "",
			baolauLeg("plane", "Air", "HUI", "DAD", d+" 10:00", d+" 10:50", 50))}})
	var nd *baolauNoData
	if err := baolauNotice(a, 0); !errors.As(err, &nd) || !strings.Contains(nd.hint, "only part") || !strings.Contains(nd.hint, baolauTestPageURL) {
		t.Fatalf("notice = %v, want a no-hit hint saying only part of the list came back, with the link", err)
	}
}

// A complete answer with no ground departure is a real empty day.
func TestBaolauCompleteEmptyAnswerSaysNothingOnFile(t *testing.T) {
	var nd *baolauNoData
	if err := baolauNotice(&baolauAnswer{PageURL: baolauTestPageURL, Departures: []baolauDepartureAnswer{}}, 0); !errors.As(err, &nd) || !strings.Contains(nd.hint, "no train, bus or ferry departures on file") {
		t.Fatalf("notice = %v", err)
	}
}

// A leg whose own times cannot be read drops its departure.
func TestBaolauUnreadableLegTimeDropsTheDeparture(t *testing.T) {
	d := baolauTestDate
	a := baolauAnswerFrom(t, bm{"currency": "USD", "departures": []bm{
		baolauDeparture("leg-bad", d+" 09:00", d+" 11:00", 120, 7, "2026-12-22T10:00:00+07:00", "",
			baolauLeg("train", "Rail", "A", "B", d+" 09:00", "later", 120)),
	}})
	baolauClean(a, baolauTestNow)
	if len(a.Departures) != 0 || a.dropped != 1 {
		t.Errorf("kept %d, dropped %d; a leg without a readable time must drop its departure", len(a.Departures), a.dropped)
	}
}

// Invisible direction and format characters (Unicode Cf) never reach output:
// a link holding one is refused, and labels lose them. A link with raw
// whitespace (which could carry a second, unchecked link) is refused too.
func TestBaolauRefusesInvisibleFormatCharacters(t *testing.T) {
	// Built from code points so the source holds no invisible character.
	rlo, zwsp := string(rune(0x202E)), string(rune(0x200B))
	if got := baolauSanitizeURL("https://www.baolau.com/en/s/" + rlo + "gnirt"); got != "" {
		t.Errorf("link with U+202E kept: %q", got)
	}
	if got := baolauSanitizeURL("https://www.baolau.com/x https://evil.example/"); got != "" {
		t.Errorf("link with a space kept: %q", got)
	}
	if got := baolauText("Hue" + rlo + " Station" + zwsp); strings.ContainsAny(got, rlo+zwsp) {
		t.Errorf("label kept a format character: %q", got)
	}
}

// A departure without legs is unreadable, so an answer of only such rows is a
// failed check, not an empty day.
func TestBaolauDepartureWithoutLegsCountsAsUnreadable(t *testing.T) {
	d := baolauTestDate
	a := baolauAnswerFrom(t, bm{"currency": "USD", "departures": []bm{
		baolauDeparture("no-legs", d+" 09:00", d+" 11:00", 120, 7, "2026-12-22T10:00:00+07:00", ""),
	}})
	baolauClean(a, baolauTestNow)
	if a.dropped != 1 {
		t.Errorf("dropped = %d, want the leg-less departure counted", a.dropped)
	}
}

// The partial-list check reads the whole note, before it is shortened for
// display, and the partial case's error text does not claim an empty day.
func TestBaolauPartialListReadsTheWholeNote(t *testing.T) {
	a := &baolauAnswer{Departures: []baolauDepartureAnswer{}, Note: strings.Repeat("x", 300) + " Showing 25\nof 51 departures"}
	var nd *baolauNoData
	err := baolauNotice(a, 0)
	if !errors.As(err, &nd) || !strings.Contains(nd.hint, "only part") {
		t.Fatalf("notice = %v, want the partial-list hint", err)
	}
	if strings.Contains(err.Error(), "no departures on file") {
		t.Errorf("partial-list error text %q claims an empty day", err.Error())
	}
}
