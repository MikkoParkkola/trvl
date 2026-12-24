package flights

import (
	"context"
	"strings"
	"testing"
	"time"
)

// MIK-11488 parts 1 and 5: a Google row without fares says when Google can be
// asked again, who set that time, and carries the exact page to open.

func TestGoogleMissNote(t *testing.T) {
	until := time.Date(2026, 12, 24, 14, 32, 0, 400_000_000, time.UTC)
	link := "https://www.google.com/travel/flights?tfs=abc"
	hint, retry := googleMissNote(until, true, link, time.UTC)
	if retry != "2026-12-24T14:32:01Z" {
		t.Errorf("retry_after = %q, want the deadline rounded up to the second", retry)
	}
	for _, want := range []string{"Google can be asked again after 2026-12-24 14:32:01 UTC", "the time Google named", "open this search in your browser: " + link} {
		if !strings.Contains(hint, want) {
			t.Errorf("hint %q lacks %q", hint, want)
		}
	}
	hint, _ = googleMissNote(until, false, link, time.UTC)
	if !strings.Contains(hint, "trvl's default pause") || strings.Contains(hint, "the time Google named") {
		t.Errorf("a default pause must say so: %q", hint)
	}
	hint, retry = googleMissNote(time.Time{}, false, link, time.UTC)
	if retry != "" || strings.Contains(hint, "asked again") || !strings.Contains(hint, link) {
		t.Errorf("no pause: hint %q retry %q; want the link only", hint, retry)
	}
}

// The link is the exact page trvl asks: one-way, round trip, and the list
// page for a pair searched from an airport list.
func TestGoogleMissLinkIsTheExactPage(t *testing.T) {
	ctx := context.Background()
	oneWay := googleMissLink(ctx, "HEL", "NRT", "2027-03-01", SearchOptions{})
	if oneWay != GooglePageURL("HEL", "NRT", "2027-03-01", SearchOptions{}) || !strings.Contains(oneWay, "tfs=") {
		t.Errorf("one-way link = %q", oneWay)
	}
	rt := SearchOptions{ReturnDate: "2027-03-10"}
	if got := googleMissLink(ctx, "HEL", "NRT", "2027-03-01", rt); got != GooglePageURL("HEL", "NRT", "2027-03-01", rt) || got == oneWay {
		t.Errorf("round-trip link = %q, want its own page", got)
	}
	listURL := GoogleListPageURL([]string{"AMS", "RTM"}, []string{"BCN", "GRO"}, "2027-03-01", SearchOptions{})
	lctx := context.WithValue(ctx, listPageKey{}, &listPage{date: "2027-03-01", url: listURL})
	if got := googleMissLink(lctx, "AMS", "BCN", "2027-03-01", SearchOptions{}); got != listURL {
		t.Errorf("list pair link = %q, want the list page %q", got, listURL)
	}
}
