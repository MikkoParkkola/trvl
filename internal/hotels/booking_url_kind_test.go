package hotels

import (
	"context"
	"net/url"
	"testing"
	"time"

	"github.com/MikkoParkkola/trvl/internal/batchexec"
	"github.com/MikkoParkkola/trvl/internal/breaker"
	"github.com/MikkoParkkola/trvl/internal/models"
)

// A Booking.com property link only reproduces the result at its price when it
// carries the stay dates (MIK-11197).
func TestWithBookingStay(t *testing.T) {
	got := withBookingStay("https://www.booking.com/hotel/it/x.html", "2027-03-01", "2027-03-03", 2, nil)
	u, err := url.Parse(got)
	if err != nil {
		t.Fatal(err)
	}
	q := u.Query()
	if q.Get("checkin") != "2027-03-01" || q.Get("checkout") != "2027-03-03" || q.Get("group_adults") != "2" {
		t.Fatalf("stay query = %v", q)
	}
	if models.ClassifyBookingURL("booking", got) != models.BookingURLOffer {
		t.Fatalf("a dated property link must classify as offer: %s", got)
	}
	if again := withBookingStay(got, "2027-03-01", "2027-03-03", 2, nil); again != got {
		t.Fatalf("not idempotent: %s", again)
	}
	if bare := withBookingStay("https://www.booking.com/hotel/it/x.html", "", "", 0, nil); bare != "https://www.booking.com/hotel/it/x.html" {
		t.Fatalf("without dates the link must stay as it is, got %s", bare)
	}
	if empty := withBookingStay("", "2027-03-01", "2027-03-03", 2, nil); empty != "" {
		t.Fatalf("an empty link stays empty, got %q", empty)
	}
}

// MIK-11564: guests is the whole party, so a family of four with two children
// asks Booking.com for two adults and two children with their ages.
func TestBookingAddressesCarryTheRealParty(t *testing.T) {
	ages := []int{7, 10}
	search, err := url.Parse(buildBookingSearchURL("Berlin", "2026-08-10", "2026-08-12", "EUR", 2, ages, 0))
	if err != nil {
		t.Fatal(err)
	}
	stay, err := url.Parse(withBookingStay("https://www.booking.com/hotel/it/x.html", "2027-03-01", "2027-03-03", 4, ages))
	if err != nil {
		t.Fatal(err)
	}
	for name, u := range map[string]*url.URL{"search": search, "property": stay} {
		q := u.Query()
		if q.Get("group_adults") != "2" || q.Get("group_children") != "2" {
			t.Errorf("%s: adults/children = %q/%q, want 2/2", name, q.Get("group_adults"), q.Get("group_children"))
		}
		if got := q["age"]; len(got) != 2 || got[0] != "7" || got[1] != "10" {
			t.Errorf("%s: age = %v, want [7 10]", name, got)
		}
	}
	plain, _ := url.Parse(buildBookingSearchURL("Berlin", "2026-08-10", "2026-08-12", "EUR", 2, nil, 0))
	if q := plain.Query(); q.Get("group_children") != "0" || len(q["age"]) != 0 {
		t.Errorf("no ages must leave the request as before, got %v", q)
	}
}

// AC2: a Google Hotels result and a direct-provider result each get the correct
// kind through the real search path.
func TestSearchHotels_BookingURLKinds(t *testing.T) {
	origFetch, origBooking, origTimeout, origBreaker := fetchHotelPageFullFn, SearchBooking, hotelAuxProviderTimeout, hotelBreaker
	t.Cleanup(func() {
		fetchHotelPageFullFn, SearchBooking, hotelAuxProviderTimeout, hotelBreaker = origFetch, origBooking, origTimeout, origBreaker
	})
	hotelBreaker = breaker.NewWithConfig(1, time.Minute)
	hotelAuxProviderTimeout = 40 * time.Millisecond
	fetchHotelPageFullFn = func(_ context.Context, _ *batchexec.Client, _ string, _ HotelSearchOptions, _ int, _ string) (parseResult, error) {
		return parseResult{Hotels: []models.HotelResult{{Name: "Google Only Hotel", Price: 150, Currency: "EUR", Lat: 41.9, Lon: 12.5}}}, nil
	}
	SearchBooking = func(_ context.Context, _ string, _ HotelSearchOptions) ([]models.HotelResult, error) {
		return []models.HotelResult{{
			Name: "Direct Booking Hotel", Price: 90, Currency: "EUR", Lat: 41.95, Lon: 12.55,
			BookingURL: withBookingStay("https://www.booking.com/hotel/it/direct.html", "2027-03-01", "2027-03-03", 2, nil),
		}}, nil
	}
	res, err := SearchHotels(context.Background(), "Rome kinds", HotelSearchOptions{
		CheckIn: "2027-03-01", CheckOut: "2027-03-03", Currency: "EUR", MaxPages: 1, CenterLat: 41.9, CenterLon: 12.5,
	})
	if err != nil {
		t.Fatal(err)
	}
	kinds := map[string]models.BookingURLKind{}
	for _, h := range res.Hotels {
		kinds[h.Name] = h.BookingURLKind
		if h.BookingURL != "" && h.BookingURLKind == "" {
			t.Errorf("%s has a link but no kind", h.Name)
		}
	}
	if kinds["Google Only Hotel"] != models.BookingURLSearch {
		t.Errorf("google hotel kind = %q, want search", kinds["Google Only Hotel"])
	}
	if kinds["Direct Booking Hotel"] != models.BookingURLOffer {
		t.Errorf("direct booking hotel kind = %q, want offer", kinds["Direct Booking Hotel"])
	}
}
