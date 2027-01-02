package hotels

import (
	"context"
	"net/http"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/MikkoParkkola/trvl/internal/models"
)

// soon is a deadline no test here reaches.
func soon() time.Time { return time.Now().Add(time.Minute) }

// withRoomSource sets the optional SerpAPI key, so the search's room step has
// a source to ask for every hotel with Google's ID (0x…:0x…); "" leaves it none.
func withRoomSource(t *testing.T, key string) {
	t.Helper()
	orig := serpapiAPIKeyFunc
	serpapiAPIKeyFunc = func() string { return key }
	t.Cleanup(func() { serpapiAPIKeyFunc = orig })
	t.Setenv("GOOGLE_HOTELS_DETAIL_API_BASE", "")
	// Refusals recorded by other tests would keep the relay unasked.
	limits := HotelRateManager
	HotelRateManager = NewRateManager()
	t.Cleanup(func() { HotelRateManager = limits })
}

// recordRoomLookups replaces the room lookup with fn and returns the hotel IDs
// it was asked for.
func recordRoomLookups(t *testing.T, fn func(RoomSearchOptions) (*RoomAvailability, error)) func() []string {
	t.Helper()
	orig := fetchRoomAvailability
	t.Cleanup(func() { fetchRoomAvailability = orig })
	var mu sync.Mutex
	var asked []string
	fetchRoomAvailability = func(_ context.Context, o RoomSearchOptions) (*RoomAvailability, error) {
		mu.Lock()
		asked = append(asked, o.HotelID)
		mu.Unlock()
		if fn == nil {
			return &RoomAvailability{}, nil
		}
		return fn(o)
	}
	return func() []string {
		mu.Lock()
		defer mu.Unlock()
		out := slices.Clone(asked)
		slices.Sort(out)
		return out
	}
}

func TestEnrichHotelRooms_AsksOnlyWhereASourceCanAnswer(t *testing.T) {
	booking := []models.PriceSource{{Provider: "booking", BookingURL: "https://www.booking.com/hotel/at/x.html"}}
	// A rental site's own ID means nothing to SerpAPI, which looks up Google's.
	hotels := []models.HotelResult{{HotelID: "6ccdb0dd13d37e0ab4defaca367939d5"}, {HotelID: "4711"}, {HotelID: "0x1:0x2"}, {HotelID: "linked", Sources: booking}}
	for _, tt := range []struct {
		name     string
		key      string
		relay    bool
		children []int
		refused  bool
		want     []string
	}{
		{name: "nothing configured", want: []string{"linked"}},
		{name: "SerpAPI key", key: "k", want: []string{"0x1:0x2", "linked"}},
		{name: "relay", relay: true, want: []string{"0x1:0x2", "4711", "6ccdb0dd13d37e0ab4defaca367939d5", "linked"}},
		{name: "relay after Google refused", relay: true, refused: true, want: []string{"linked"}},
		{name: "relay cannot price children", relay: true, children: []int{7}, want: []string{"linked"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			withRoomSource(t, tt.key)
			if tt.relay {
				withRelay(t, func(http.ResponseWriter, *http.Request) {})
			}
			asked := recordRoomLookups(t, nil)
			enrichHotelRooms(context.Background(), slices.Clone(hotels), HotelSearchOptions{ChildrenAges: tt.children, googleRefused: tt.refused}, soon())
			if got := asked(); !slices.Equal(got, tt.want) {
				t.Errorf("asked for rooms of %q, want %q", got, tt.want)
			}
		})
	}
}

// A source that never answers costs the search no more than the deadline, and
// the rooms that did arrive are kept.
func TestEnrichHotelRooms_ReturnsAtTheDeadline(t *testing.T) {
	withRoomSource(t, "k")
	release := make(chan struct{})
	t.Cleanup(func() { close(release) })
	asked := recordRoomLookups(t, func(o RoomSearchOptions) (*RoomAvailability, error) {
		if o.HotelID == "0x1:0xa" {
			<-release // ignores its context
		}
		return &RoomAvailability{Rooms: []RoomType{{Name: "Double", NightlyPrice: 90, Currency: "EUR"}}}, nil
	})
	done := make(chan []models.HotelResult, 1)
	go func() {
		done <- enrichHotelRooms(context.Background(), []models.HotelResult{{HotelID: "0x1:0xa"}, {HotelID: "0x1:0xb"}},
			HotelSearchOptions{Currency: "EUR"}, time.Now().Add(300*time.Millisecond))
	}()
	select {
	case got := <-done:
		if len(got[0].RoomTypes) != 0 || len(got[1].RoomTypes) != 1 {
			t.Errorf("rooms = %d and %d, want 0 and 1", len(got[0].RoomTypes), len(got[1].RoomTypes))
		}
		if want := []string{"0x1:0xa", "0x1:0xb"}; !slices.Equal(asked(), want) {
			t.Errorf("asked for rooms of %q, want %q", asked(), want)
		}
	case <-time.After(4 * time.Second):
		t.Fatal("the search waited for a source that never answers")
	}
}

// The whole search returns on time when a room source hangs.
func TestSearchHotels_AHangingRoomSourceDoesNotHoldTheList(t *testing.T) {
	stubGooglePages(t, func(offset int) (parseResult, error) {
		rows := googleHotels("H", 1)
		rows[0].HotelID = "0x1:0xa"
		if offset > 0 {
			rows = nil
		}
		return parseResult{Hotels: rows}, nil
	})
	withRoomSource(t, "k")
	release := make(chan struct{})
	t.Cleanup(func() { close(release) })
	asked := recordRoomLookups(t, func(RoomSearchOptions) (*RoomAvailability, error) {
		<-release
		return nil, nil
	})
	orig := hotelRoomsDoneBy
	hotelRoomsDoneBy = 2 * time.Second
	t.Cleanup(func() { hotelRoomsDoneBy = orig })

	done := make(chan *models.HotelSearchResult, 1)
	go func() {
		res, err := SearchHotels(context.Background(), "Corfu", HotelSearchOptions{
			CheckIn: "2027-08-10", CheckOut: "2027-08-17", Currency: "EUR", EnrichRooms: true,
		})
		if err != nil {
			t.Errorf("search: %v", err)
		}
		done <- res
	}()
	select {
	case res := <-done:
		if res == nil || len(res.Hotels) != 1 || !slices.Equal(asked(), []string{"0x1:0xa"}) {
			t.Errorf("result = %+v, rooms asked for %q; want the listed hotel, asked once", res, asked())
		}
	case <-time.After(20 * time.Second):
		t.Fatal("the search waited for the room source")
	}
}

func TestEnrichHotelRooms_NoTimeLeftAsksNobody(t *testing.T) {
	withRoomSource(t, "k")
	asked := recordRoomLookups(t, nil)
	enrichHotelRooms(context.Background(), []models.HotelResult{{HotelID: "0x1:0x2"}}, HotelSearchOptions{}, time.Now().Add(-time.Second))
	time.Sleep(100 * time.Millisecond) // a lookup would start in the background
	if got := asked(); len(got) != 0 {
		t.Errorf("asked for rooms of %q after the deadline", got)
	}
}

// The search has just read Google's pages, and Google's own room calls carry
// no rooms: a lookup made for a search row leaves Google alone, while a lookup
// the user asked for still tries them.
func TestGetRoomAvailability_SearchRowLeavesGoogleAlone(t *testing.T) {
	for _, row := range []bool{false, true} {
		var mu sync.Mutex
		hits := 0
		count := func(w http.ResponseWriter, _ *http.Request) {
			mu.Lock()
			hits++
			mu.Unlock()
			w.WriteHeader(http.StatusNotFound)
		}
		roomLookupWorld(t, googleRoutes{count, count, count}, false)
		_, err := GetRoomAvailabilityWithOpts(context.Background(), RoomSearchOptions{
			HotelID: sacherPlaceIDRooms, CheckIn: lookupCheckIn, CheckOut: lookupCheckOut, Currency: "USD", searchRow: row,
		})
		if err != nil {
			t.Fatal(err)
		}
		mu.Lock()
		if (hits == 0) != row {
			t.Errorf("searchRow=%v: %d requests to Google", row, hits)
		}
		mu.Unlock()
	}
}

// The relay is another way to Google. Once Google has refused a search, the
// search does not put its next question through it.
func TestSearchHotels_RefusalKeepsTheRelayUnasked(t *testing.T) {
	for _, refused := range []bool{false, true} {
		withRoomSource(t, "")
		withRelay(t, func(http.ResponseWriter, *http.Request) {})
		asked := recordRoomLookups(t, nil)
		stubGooglePages(t, func(offset int) (parseResult, error) {
			switch {
			case offset == 0:
				return parseResult{Hotels: []models.HotelResult{{HotelID: "h", Name: "Hotel One", Price: 100, Currency: "EUR"}}}, nil
			case refused:
				return parseResult{}, errGoogleQuota
			}
			return parseResult{}, nil
		})
		if _, err := SearchHotels(context.Background(), "Corfu", HotelSearchOptions{
			CheckIn: "2027-08-10", CheckOut: "2027-08-17", Currency: "EUR", MaxPages: 3, EnrichRooms: true,
		}); err != nil {
			t.Fatal(err)
		}
		if got := asked(); (len(got) == 0) != refused {
			t.Errorf("refused=%v: rooms asked for %q", refused, got)
		}
	}
}

// Another search can start Google's cooldown while this one still gets its
// pages: the relay stays unasked then too.
func TestSearchHotels_SharedCooldownKeepsTheRelayUnasked(t *testing.T) {
	for _, cooling := range []bool{false, true} {
		withRoomSource(t, "")
		withRelay(t, func(http.ResponseWriter, *http.Request) {})
		asked := recordRoomLookups(t, nil)
		stubGooglePages(t, func(offset int) (parseResult, error) {
			for i := 0; cooling && i < throttleAfter; i++ {
				HotelRateManager.Record429("google")
			}
			if offset > 0 {
				return parseResult{}, nil
			}
			return parseResult{Hotels: []models.HotelResult{{HotelID: "h", Name: "Hotel One", Price: 100, Currency: "EUR"}}}, nil
		})
		if _, err := SearchHotels(context.Background(), "Corfu", HotelSearchOptions{
			CheckIn: "2027-08-10", CheckOut: "2027-08-17", Currency: "EUR", MaxPages: 1, EnrichRooms: true,
		}); err != nil {
			t.Fatal(err)
		}
		if got := asked(); (len(got) == 0) != cooling {
			t.Errorf("cooling=%v: rooms asked for %q", cooling, got)
		}
	}
}

func TestGetRoomAvailability_RefusalKeepsTheRelayUnasked(t *testing.T) {
	for _, refused := range []bool{false, true} {
		gone := func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNotFound) }
		roomLookupWorld(t, googleRoutes{gone, gone, gone}, false)
		var hits atomic.Int32
		withRelay(t, func(w http.ResponseWriter, _ *http.Request) {
			hits.Add(1)
			w.WriteHeader(http.StatusNotFound)
		})
		if _, err := GetRoomAvailabilityWithOpts(context.Background(), RoomSearchOptions{
			HotelID: sacherPlaceIDRooms, CheckIn: lookupCheckIn, CheckOut: lookupCheckOut, Currency: "USD",
			searchRow: true, googleRefused: refused,
		}); err != nil {
			t.Fatal(err)
		}
		if (hits.Load() == 0) != refused {
			t.Errorf("refused=%v: %d requests to the relay", refused, hits.Load())
		}
	}
}

// A search row that Booking.com has answered does not wait for the relay.
func TestGetRoomAvailability_AnsweredSearchRowSkipsTheRelay(t *testing.T) {
	roomLookupWorld(t, googleRoutes{}, false)
	taxes := true
	orig := FetchBookingRooms
	t.Cleanup(func() { FetchBookingRooms = orig })
	FetchBookingRooms = func(context.Context, string, string, string, string) ([]RoomType, error) {
		return []RoomType{{Name: "Double", Price: 120, NightlyPrice: 120, TotalPrice: 240, TaxesFeesIncluded: &taxes, Currency: "EUR", Provider: "Booking.com"}}, nil
	}
	for _, row := range []bool{false, true} {
		asked := make(chan struct{}, 8)
		withRelay(t, func(w http.ResponseWriter, _ *http.Request) {
			asked <- struct{}{}
			w.WriteHeader(http.StatusNotFound)
		})
		av, err := GetRoomAvailabilityWithOpts(context.Background(), RoomSearchOptions{
			HotelID: sacherPlaceIDRooms, CheckIn: lookupCheckIn, CheckOut: lookupCheckOut, Currency: "EUR",
			BookingURL: "https://www.booking.com/hotel/at/x.html", searchRow: row, Location: "",
		})
		if err != nil || len(av.Rooms) == 0 {
			t.Fatalf("searchRow=%v: rooms %+v, err %v", row, av, err)
		}
		if row && len(asked) > 0 {
			t.Error("the relay was asked although Booking.com had answered")
		}
	}
}

// Converting a room's price is part of the room step: it ends at the deadline.
func TestEnrichHotelRooms_ConvertsPricesWithinTheDeadline(t *testing.T) {
	withRoomSource(t, "k")
	recordRoomLookups(t, func(RoomSearchOptions) (*RoomAvailability, error) {
		return &RoomAvailability{Rooms: []RoomType{{Name: "Double", Price: 100, Currency: "CZK"}, {Name: "Twin", Price: 90, Currency: "CZK"}}}, nil
	})
	orig := convertCurrencyFn
	t.Cleanup(func() { convertCurrencyFn = orig })
	converted := false
	convertCurrencyFn = func(ctx context.Context, amount float64, from, _ string) (float64, string) {
		converted = true
		if _, limited := ctx.Deadline(); !limited {
			t.Error("the conversion has no deadline")
		}
		return amount, from
	}
	enrichHotelRooms(context.Background(), []models.HotelResult{{HotelID: "0x1:0x2"}}, HotelSearchOptions{Currency: "EUR"}, soon())
	if !converted {
		t.Error("no price was converted, so this test proves nothing")
	}
}
