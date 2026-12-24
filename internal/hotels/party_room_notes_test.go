package hotels

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

// MIK-11564: what a room lookup says about the party, and what it writes into
// the Booking.com address.

func partyRoomOptions(link string, guests int, ages ...int) RoomSearchOptions {
	return RoomSearchOptions{
		HotelID: "/g/777", CheckIn: "2027-05-03", CheckOut: "2027-05-05",
		BookingURL: link, Guests: guests, ChildrenAges: ages,
	}
}

func stubBookingRooms(t *testing.T, seen *string) {
	t.Helper()
	useTestDefaultClient(t, http.NotFoundHandler())
	orig := FetchBookingRooms
	t.Cleanup(func() { FetchBookingRooms = orig })
	FetchBookingRooms = func(_ context.Context, rawURL, _, _, _ string) ([]RoomType, error) {
		if seen != nil {
			*seen = rawURL
		}
		return nil, nil
	}
}

// Naming no party writes two adults into the address, whatever party the link
// came with, because the reply names those two adults.
func TestBookingRoomAddressWithNoPartyHasTwoAdults(t *testing.T) {
	var address string
	stubBookingRooms(t, &address)
	link := "https://www.booking.com/hotel/it/y.html?group_adults=4&group_children=2&age=7&age=10"
	_, _ = GetRoomAvailabilityWithOpts(context.Background(), partyRoomOptions(link, 0))
	parsed, err := url.Parse(address)
	if err != nil {
		t.Fatal(err)
	}
	if q := parsed.Query(); q.Get("group_adults") != "2" || q.Get("group_children") != "0" || len(q["age"]) != 0 {
		t.Errorf("address = %q, want 2 adults and no children", address)
	}
}

// A relay the operator configured is not asked about a party with children.
// The reply says so once; a party of adults never mentions it.
func TestRoomReplyNamesAnUnaskedRelay(t *testing.T) {
	stubBookingRooms(t, nil)
	relay := httptest.NewServer(http.NotFoundHandler())
	defer relay.Close()
	t.Setenv("GOOGLE_HOTELS_DETAIL_API_BASE", relay.URL)
	prev := googleRoomDetailEnabled
	googleRoomDetailEnabled = true
	defer func() { googleRoomDetailEnabled = prev }()

	link := "https://www.booking.com/hotel/it/y.html"
	withKids, err := GetRoomAvailabilityWithOpts(context.Background(), partyRoomOptions(link, 4, 7, 10))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(withKids.Notice, "room-detail relay") != 1 {
		t.Errorf("notice = %q, want the relay named once", withKids.Notice)
	}
	adultsOnly, err := GetRoomAvailabilityWithOpts(context.Background(), partyRoomOptions(link, 2))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(adultsOnly.Notice, "room-detail relay") {
		t.Errorf("an adults-only party must not name the relay: %q", adultsOnly.Notice)
	}
}
