package hotels

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/MikkoParkkola/trvl/internal/batchexec"
	"github.com/MikkoParkkola/trvl/internal/breaker"
	"github.com/MikkoParkkola/trvl/internal/models"
	"github.com/MikkoParkkola/trvl/internal/serpapi"
)

// MIK-11564: guests is the whole party. The price and room requests turn it
// into adults and children once, so a child is never also an adult.

func TestGooglePriceCallSendsAdultsAndChildrenOnce(t *testing.T) {
	in, _ := parseDateArray("2027-04-10")
	out, _ := parseDateArray("2027-04-12")
	want := "f.req=" + batchexec.BuildHotelPricePayloadWithOccupancy("/g/123", in, out, "USD", 2, []int{7, 10})

	var direct requestLog
	useTestDefaultClient(t, direct.handler())
	_, _ = hotelPricesRPC(context.Background(), HotelPriceOpts{
		HotelID: "/g/123", CheckIn: "2027-04-10", CheckOut: "2027-04-12", Currency: "USD",
		Guests: 4, ChildrenAges: []int{7, 10},
	})
	if !direct.sawBody(want) {
		t.Errorf("price call for guests 4 with ages 7 and 10 must carry 2 adults and 2 children; bodies %q", direct.bodies)
	}

	var viaRooms requestLog
	useTestDefaultClient(t, viaRooms.handler())
	_, _, _ = tryBatchExecutePrices(context.Background(), RoomSearchOptions{
		HotelID: "/g/123", CheckIn: "2027-04-10", CheckOut: "2027-04-12", Currency: "USD",
		Guests: 4, ChildrenAges: []int{7, 10},
	})
	if !viaRooms.sawBody(want) {
		t.Errorf("room-path price call must carry 2 adults and 2 children; bodies %q", viaRooms.bodies)
	}
}

func TestGoogleRoomDetailSkipsPartiesWithChildren(t *testing.T) {
	queries := make(chan map[string][]string, 4)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		queries <- r.URL.Query()
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()
	t.Setenv("GOOGLE_HOTELS_DETAIL_API_BASE", srv.URL)
	prev := googleRoomDetailEnabled
	googleRoomDetailEnabled = true
	defer func() { googleRoomDetailEnabled = prev }()

	base := RoomSearchOptions{HotelID: "0x123:0x456", CheckIn: "2027-04-10", CheckOut: "2027-04-12", Currency: "EUR"}
	family := base
	family.Guests, family.ChildrenAges = 4, []int{7, 10}
	tryGoogleRoomDetail(context.Background(), family)
	adultsOnly := base
	adultsOnly.Guests = 3
	tryGoogleRoomDetail(context.Background(), adultsOnly)

	close(queries)
	var got []map[string][]string
	for q := range queries {
		got = append(got, q)
	}
	if len(got) != 1 {
		t.Fatalf("requests = %d, want 1 (a party with children is not sent to the relay)", len(got))
	}
	if q := got[0]; q["adults"][0] != "3" || len(q["children"]) != 0 || len(q["childAges"]) != 0 {
		t.Errorf("adults-only request = %v, want adults 3 and no children", q)
	}
}

func TestSerpAPIRoomFallbackSendsAdultsAndChildrenOnce(t *testing.T) {
	const placeID = "0x1111111111111111:0x2222222222222222"
	origKey, origResolve, origSearch := serpapiAPIKeyFunc, serpapiResolveGoogleMapsPlaceFunc, serpapiSearchHotelsFunc
	t.Cleanup(func() {
		serpapiAPIKeyFunc, serpapiResolveGoogleMapsPlaceFunc, serpapiSearchHotelsFunc = origKey, origResolve, origSearch
	})
	serpapiAPIKeyFunc = func() string { return "test-key" }
	serpapiResolveGoogleMapsPlaceFunc = func(context.Context, string) (*serpapi.MapsPlace, error) {
		return &serpapi.MapsPlace{Title: "Party Test Hotel", Address: "1 Test Street, Ischia, Italy", DataID: placeID}, nil
	}
	var seen []serpapi.SearchOptions
	serpapiSearchHotelsFunc = func(_ context.Context, o serpapi.SearchOptions) (*serpapi.Response, error) {
		seen = append(seen, o)
		return &serpapi.Response{}, nil
	}

	trySerpAPIRoomFallback(context.Background(), RoomSearchOptions{
		HotelID: placeID, CheckIn: "2027-04-10", CheckOut: "2027-04-12", Currency: "EUR",
		Guests: 4, ChildrenAges: []int{7, 10},
	})
	if len(seen) == 0 {
		t.Fatal("no SerpAPI search was made")
	}
	if seen[0].Adults != 2 || !slices.Equal(seen[0].ChildrenAges, []int{7, 10}) {
		t.Errorf("SerpAPI search = adults %d, ages %v; want 2 adults and ages [7 10]", seen[0].Adults, seen[0].ChildrenAges)
	}
}

// Ages without guests: the default two adults stay, the children come on top.
func TestSearchHotelsWithAgesOnlyKeepsTwoAdults(t *testing.T) {
	origFetch, origBreaker, origTimeout := fetchHotelPageFullFn, hotelBreaker, hotelAuxProviderTimeout
	t.Cleanup(func() {
		fetchHotelPageFullFn, hotelBreaker, hotelAuxProviderTimeout = origFetch, origBreaker, origTimeout
	})
	hotelBreaker = breaker.NewWithConfig(1, time.Minute)
	hotelAuxProviderTimeout = 40 * time.Millisecond
	var seen []HotelSearchOptions
	fetchHotelPageFullFn = func(_ context.Context, _ *batchexec.Client, _ string, o HotelSearchOptions, _ int, _ string) (parseResult, error) {
		seen = append(seen, o)
		return parseResult{Hotels: []models.HotelResult{{Name: "Any Hotel", Price: 100, Currency: "EUR"}}}, nil
	}
	_, err := SearchHotels(context.Background(), "Rome party", HotelSearchOptions{
		CheckIn: "2027-03-01", CheckOut: "2027-03-03", Currency: "EUR", MaxPages: 1, ChildrenAges: []int{7, 10},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(seen) == 0 {
		t.Fatal("no Google fetch was made")
	}
	if adults, children := models.PartyOf(seen[0].Guests, seen[0].ChildrenAges); adults != 2 || children != 2 {
		t.Errorf("ages only: party = %d adults, %d children; want 2 and 2 (guests %d)", adults, children, seen[0].Guests)
	}
}

func TestSerpAPIPriceFallbackSendsTheRequestedParty(t *testing.T) {
	const placeID = "0x1111111111111111:0x2222222222222222"
	origKey, origResolve, origSearch := serpapiAPIKeyFunc, serpapiResolveGoogleMapsPlaceFunc, serpapiSearchHotelsFunc
	t.Cleanup(func() {
		serpapiAPIKeyFunc, serpapiResolveGoogleMapsPlaceFunc, serpapiSearchHotelsFunc = origKey, origResolve, origSearch
	})
	serpapiAPIKeyFunc = func() string { return "test-key" }
	serpapiResolveGoogleMapsPlaceFunc = func(context.Context, string) (*serpapi.MapsPlace, error) {
		return &serpapi.MapsPlace{Title: "Party Test Hotel", Address: "1 Test Street, Ischia, Italy", DataID: placeID}, nil
	}
	var seen []serpapi.SearchOptions
	serpapiSearchHotelsFunc = func(_ context.Context, o serpapi.SearchOptions) (*serpapi.Response, error) {
		seen = append(seen, o)
		return &serpapi.Response{}, nil
	}
	trySerpAPIPriceFallback(context.Background(), HotelPriceOpts{
		HotelID: placeID, CheckIn: "2027-04-10", CheckOut: "2027-04-12", Guests: 4, ChildrenAges: []int{7, 10},
	})
	if len(seen) == 0 || seen[0].Adults != 2 || !slices.Equal(seen[0].ChildrenAges, []int{7, 10}) {
		t.Errorf("SerpAPI price search = %+v, want 2 adults and ages [7 10]", seen)
	}
}

func TestBookingRoomFetchCarriesTheRequestedParty(t *testing.T) {
	useTestDefaultClient(t, http.NotFoundHandler())
	orig := FetchBookingRooms
	t.Cleanup(func() { FetchBookingRooms = orig })
	var asked string
	FetchBookingRooms = func(_ context.Context, rawURL, _, _, _ string) ([]RoomType, error) {
		asked = rawURL
		return nil, nil
	}
	_, _ = GetRoomAvailabilityWithOpts(context.Background(), RoomSearchOptions{
		HotelID: "/g/123", CheckIn: "2027-04-10", CheckOut: "2027-04-12", Currency: "EUR",
		Guests: 4, ChildrenAges: []int{7, 10},
		BookingURL: "https://www.booking.com/hotel/it/x.html?group_adults=2&group_children=0",
	})
	u, err := url.Parse(asked)
	if err != nil {
		t.Fatal(err)
	}
	q := u.Query()
	if q.Get("group_adults") != "2" || q.Get("group_children") != "2" || len(q["age"]) != 2 {
		t.Errorf("room fetch address = %q, want 2 adults, 2 children and their ages", asked)
	}
}

// The reply names the party it was priced for; extra rooms get one plain note.
func TestRoomReplyNamesThePartyAndExtraRooms(t *testing.T) {
	useTestDefaultClient(t, http.NotFoundHandler())
	orig := FetchBookingRooms
	t.Cleanup(func() { FetchBookingRooms = orig })
	FetchBookingRooms = func(context.Context, string, string, string, string) ([]RoomType, error) {
		return []RoomType{{Name: "Double Room", Price: 120, Currency: "EUR", Provider: "Booking.com", Source: "booking.com"}}, nil
	}
	av, err := GetRoomAvailabilityWithOpts(context.Background(), RoomSearchOptions{
		HotelID: "/g/123", CheckIn: "2027-04-10", CheckOut: "2027-04-12", Currency: "EUR",
		Guests: 4, ChildrenAges: []int{7, 10}, Rooms: 2,
		BookingURL: "https://www.booking.com/hotel/it/x.html",
	})
	if err != nil {
		t.Fatal(err)
	}
	if av.Party == nil || av.Party.Adults != 2 || !slices.Equal(av.Party.ChildrenAges, []int{7, 10}) || av.Party.Rooms != 2 {
		t.Errorf("party = %+v, want 2 adults, ages [7 10], 2 rooms", av.Party)
	}
	if !strings.Contains(av.Notice, "one room") {
		t.Errorf("notice = %q, want the one-room note for 2 rooms", av.Notice)
	}
	one, err := GetRoomAvailabilityWithOpts(context.Background(), RoomSearchOptions{
		HotelID: "/g/123", CheckIn: "2027-04-10", CheckOut: "2027-04-12", Currency: "EUR",
		BookingURL: "https://www.booking.com/hotel/it/x.html",
	})
	if err != nil {
		t.Fatal(err)
	}
	if one.Party == nil || one.Party.Adults != 2 || one.Party.Rooms != 1 || strings.Contains(one.Notice, "one room") {
		t.Errorf("default party = %+v notice %q, want 2 adults, 1 room and no room note", one.Party, one.Notice)
	}
}
