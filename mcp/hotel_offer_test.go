package mcp

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/MikkoParkkola/trvl/internal/hotels"
	"github.com/MikkoParkkola/trvl/internal/models"
	"github.com/MikkoParkkola/trvl/internal/providers"
)

// offerRegistryForTest gives each test its own home, so the offer starts unanswered.
func offerRegistryForTest(t *testing.T) *providers.Registry {
	t.Helper()
	dir := t.TempDir()
	for _, key := range []string{"HOME", "USERPROFILE"} {
		t.Setenv(key, dir)
	}
	reg, err := providers.NewRegistry()
	if err != nil {
		t.Fatal(err)
	}
	return reg
}

// answerElicit plays the human: "" stands for declining or dismissing the form.
func answerElicit(answer string, calls *int) ElicitFunc {
	return func(message string, _ map[string]interface{}) (map[string]interface{}, error) {
		*calls++
		if !strings.Contains(message, "robots.txt") || !strings.Contains(message, "www.airbnb.com") {
			return nil, errors.New("consent text missing from the elicitation")
		}
		if answer == "" {
			return nil, nil
		}
		return map[string]interface{}{"enable": answer}, nil
	}
}

// #912: the human answers through the client; the assistant never does.
func TestHotelOfferNoteElicitYesEnables(t *testing.T) {
	reg := offerRegistryForTest(t)
	calls := 0
	if note := hotelOfferNote(context.Background(), reg, answerElicit("yes", &calls)); note != "" {
		t.Fatalf("accepted offer left a note: %q", note)
	}
	if calls != 1 || !reg.IsEnabled(providers.OfferedProvider) {
		t.Fatalf("calls=%d enabled=%v, want one elicitation and Airbnb enabled", calls, reg.IsEnabled(providers.OfferedProvider))
	}
	hotelOfferNote(context.Background(), reg, answerElicit("yes", &calls))
	if calls != 1 {
		t.Fatal("asked again after the user answered")
	}
}

func TestHotelOfferNoteElicitNoAndDismissRecordDecline(t *testing.T) {
	for _, answer := range []string{"no", ""} {
		reg := offerRegistryForTest(t)
		calls := 0
		hotelOfferNote(context.Background(), reg, answerElicit(answer, &calls))
		if reg.IsEnabled(providers.OfferedProvider) || reg.PendingOffer() != nil {
			t.Fatalf("answer %q: want declined and recorded", answer)
		}
	}
}

// A failed or timed-out elicitation is not an answer.
func TestHotelOfferNoteElicitErrorRecordsNothing(t *testing.T) {
	reg := offerRegistryForTest(t)
	timedOut := func(string, map[string]interface{}) (map[string]interface{}, error) {
		return nil, errors.New("elicitation: timed out")
	}
	note := hotelOfferNote(context.Background(), reg, timedOut)
	if !strings.Contains(note, "trvl providers enable airbnb") {
		t.Fatalf("note = %q, want the user-run command", note)
	}
	if reg.IsEnabled(providers.OfferedProvider) || reg.PendingOffer() == nil {
		t.Fatal("an elicitation error recorded an answer")
	}
}

// Without elicitation the assistant is told to ask the user; nothing changes.
func TestHotelOfferNoteWithoutElicitation(t *testing.T) {
	reg := offerRegistryForTest(t)
	note := hotelOfferNote(context.Background(), reg, nil)
	for _, want := range []string{"trvl providers enable airbnb", "Do not enable it"} {
		if !strings.Contains(note, want) {
			t.Fatalf("note missing %q: %q", want, note)
		}
	}
	if reg.IsEnabled(providers.OfferedProvider) || reg.PendingOffer() == nil {
		t.Fatal("no-elicitation path recorded an answer")
	}
}

// A slow answer does not hold the search: after offerWait it runs without
// Airbnb, and the answer still counts when it arrives.
func TestHotelOfferNoteSlowAnswerStillCounts(t *testing.T) {
	reg := offerRegistryForTest(t)
	saved := offerWait
	offerWait = 20 * time.Millisecond
	t.Cleanup(func() { offerWait = saved })
	release := make(chan struct{})
	slow := func(string, map[string]interface{}) (map[string]interface{}, error) {
		<-release
		return map[string]interface{}{"enable": "yes"}, nil
	}
	if note := hotelOfferNote(context.Background(), reg, slow); note != "" {
		t.Fatalf("timed-out wait returned a note: %q", note)
	}
	if hotelOfferNote(context.Background(), reg, slow) != "" {
		t.Fatal("a second search asked again while the first question was open")
	}
	close(release)
	deadline := time.Now().Add(2 * time.Second)
	for !reg.IsEnabled(providers.OfferedProvider) && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if !reg.IsEnabled(providers.OfferedProvider) {
		t.Fatal("the late yes was not recorded")
	}
}

// An accepted form without a clear yes or no is not an answer.
func TestHotelOfferNoteGarbledFormRecordsNothing(t *testing.T) {
	reg := offerRegistryForTest(t)
	garbled := func(string, map[string]interface{}) (map[string]interface{}, error) {
		return map[string]interface{}{"enable": "maybe"}, nil
	}
	if note := hotelOfferNote(context.Background(), reg, garbled); note == "" {
		t.Fatal("garbled form returned no note")
	}
	if reg.PendingOffer() == nil {
		t.Fatal("garbled form recorded an answer")
	}
}

func TestHotelOfferNoteNilRegistry(t *testing.T) {
	if note := hotelOfferNote(context.Background(), nil, nil); note != "" {
		t.Fatalf("nil registry note = %q", note)
	}
}

// The hotel handlers ask before searching and put the note in the reply text;
// the travel router and the natural-language tool reach the same handlers.
func TestHotelHandlersOfferAirbnb(t *testing.T) {
	reg := offerRegistryForTest(t)
	setOfferRegistry(reg)
	t.Cleanup(func() { setOfferRegistry(nil) })
	saved := searchHotelsFunc
	t.Cleanup(func() { searchHotelsFunc = saved })
	oneHotel := &models.HotelSearchResult{Success: true, Count: 1, Hotels: []models.HotelResult{{Name: "Rossio Inn", HotelID: "r1", Price: 80, Currency: "EUR"}}}
	searchHotelsFunc = func(context.Context, string, hotels.HotelSearchOptions) (*models.HotelSearchResult, error) {
		copy := *oneHotel
		return &copy, nil
	}
	args := map[string]any{"location": "Lisbon", "check_in": futureDateAfter(30), "check_out": futureDateAfter(32)}

	content, _, err := handleSearchHotels(context.Background(), args, nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(content) == 0 || !strings.Contains(content[0].Text, "trvl providers enable airbnb") {
		t.Fatalf("search_hotels reply lacks the Airbnb note: %+v", content)
	}

	calls := 0
	detailArgs := map[string]any{"location": "Lisbon", "check_in": args["check_in"], "check_out": args["check_out"], "include_amenities": false, "include_rooms": false}
	searchHotelsFunc = func(context.Context, string, hotels.HotelSearchOptions) (*models.HotelSearchResult, error) {
		if !reg.IsEnabled(providers.OfferedProvider) {
			t.Error("search ran before the user's yes was applied")
		}
		copy := *oneHotel
		return &copy, nil
	}
	if _, _, err := handleSearchHotelsWithDetails(context.Background(), detailArgs, answerElicit("yes", &calls), nil, nil); err != nil {
		t.Fatal(err)
	}
	if calls != 1 || !reg.IsEnabled(providers.OfferedProvider) {
		t.Fatalf("search_hotels_with_details: calls=%d enabled=%v", calls, reg.IsEnabled(providers.OfferedProvider))
	}
}

// The travel router hands the client's elicitation through to search_hotels,
// so a router-dispatched first search asks the user too.
func TestTravelRouterCarriesTheOffer(t *testing.T) {
	reg := offerRegistryForTest(t)
	setOfferRegistry(reg)
	t.Cleanup(func() { setOfferRegistry(nil) })
	saved := searchHotelsFunc
	t.Cleanup(func() { searchHotelsFunc = saved })
	searchHotelsFunc = func(context.Context, string, hotels.HotelSearchOptions) (*models.HotelSearchResult, error) {
		return &models.HotelSearchResult{Success: true}, nil
	}
	s := &Server{handlers: map[string]ToolHandler{"search_hotels": handleSearchHotels}}
	calls := 0
	args := map[string]any{"intent": "search_hotels", "params": map[string]any{"location": "Porto", "check_in": futureDateAfter(30), "check_out": futureDateAfter(31)}}
	if _, _, err := s.handleTravel(context.Background(), args, answerElicit("no", &calls), nil, nil); err != nil {
		t.Fatal(err)
	}
	if calls != 1 || reg.PendingOffer() != nil {
		t.Fatalf("router search: calls=%d pending=%v, want one question and a recorded no", calls, reg.PendingOffer() != nil)
	}
}
