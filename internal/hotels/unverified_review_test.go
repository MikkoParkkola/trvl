package hotels

import (
	"context"
	"testing"
	"time"

	"github.com/MikkoParkkola/trvl/internal/batchexec"
	"github.com/MikkoParkkola/trvl/internal/breaker"
	"github.com/MikkoParkkola/trvl/internal/models"
)

func TestUnverifiedPolicyString(t *testing.T) {
	if UnverifiedKeep.String() != "keep" || UnverifiedDrop.String() != "drop" {
		t.Fatalf("String() = %q, %q", UnverifiedKeep, UnverifiedDrop)
	}
}

// A padded type from a source must neither fail the exact match nor dodge the
// unclassified check.
func TestFilterHotels_PropertyTypeIsTrimmed(t *testing.T) {
	rows := func() []models.HotelResult {
		return []models.HotelResult{
			{Name: "padded-hostel", PropertyType: " Hostel "},
			{Name: "blank", PropertyType: "   "},
		}
	}
	if got := filterHotels(rows(), HotelSearchOptions{PropertyTypeFilter: "hostel"}); unverifiedNames(got) != "padded-hostel,blank" {
		t.Errorf("keep = %s, want both", unverifiedNames(got))
	}
	if got := filterHotels(rows(), HotelSearchOptions{PropertyTypeFilter: "hostel", Unverified: UnverifiedDrop}); unverifiedNames(got) != "padded-hostel" {
		t.Errorf("drop = %s, want only the padded hostel", unverifiedNames(got))
	}
}

// A property type that only steers the sources (a profile hint sets PropertyType
// without PropertyTypeFilter) must not filter the merged results.
func TestFilterHotels_HintOnlyPropertyTypeDoesNotFilter(t *testing.T) {
	rows := []models.HotelResult{{Name: "a", PropertyType: "hotel"}, {Name: "b", PropertyType: "hostel"}}
	got := filterHotels(append([]models.HotelResult(nil), rows...), HotelSearchOptions{PropertyType: "hostel", Unverified: UnverifiedDrop})
	if len(got) != 2 {
		t.Fatalf("hint-only filtered the results: %s", unverifiedNames(got))
	}
	key := hotelSearchKey("Rome", HotelSearchOptions{PropertyType: "hostel"})
	if key == hotelSearchKey("Rome", HotelSearchOptions{PropertyType: "hostel", PropertyTypeFilter: "hostel"}) {
		t.Fatal("hint-only and asked-for property types share a search key")
	}
}

// Inference runs before the filter: sources report no property type, the merge
// infers it from the name, then --property-type filters on the inferred value.
func TestSearchHotels_PropertyTypeFiltersInferredTypes(t *testing.T) {
	origFetch, origBooking, origTimeout, origBreaker := fetchHotelPageFullFn, SearchBooking, hotelAuxProviderTimeout, hotelBreaker
	t.Cleanup(func() {
		fetchHotelPageFullFn, SearchBooking, hotelAuxProviderTimeout, hotelBreaker = origFetch, origBooking, origTimeout, origBreaker
	})
	hotelBreaker = breaker.NewWithConfig(1, time.Minute)
	hotelAuxProviderTimeout = 40 * time.Millisecond
	fetchHotelPageFullFn = func(_ context.Context, _ *batchexec.Client, _ string, _ HotelSearchOptions, _ int, _ string) (parseResult, error) {
		return parseResult{Hotels: []models.HotelResult{
			{Name: "Sunny Hostel Rome", Price: 30, Currency: "EUR"},
			{Name: "Grand Hotel Rome", Price: 150, Currency: "EUR"},
			{Name: "Quiet Rooms", Price: 80, Currency: "EUR"},
		}}, nil
	}
	SearchBooking = func(_ context.Context, _ string, _ HotelSearchOptions) ([]models.HotelResult, error) { return nil, nil }

	search := func(location string, policy UnverifiedPolicy) []models.HotelResult {
		res, err := SearchHotels(context.Background(), location, HotelSearchOptions{
			CheckIn: "2027-03-01", CheckOut: "2027-03-03", Currency: "EUR", MaxPages: 1,
			CenterLat: 41.9, CenterLon: 12.5, PropertyType: "hostel", PropertyTypeFilter: "hostel", Unverified: policy,
		})
		if err != nil {
			t.Fatal(err)
		}
		return res.Hotels
	}
	for _, h := range search("Rome infer keep", UnverifiedKeep) {
		if h.PropertyType == "hotel" {
			t.Errorf("hostel search returned a hotel: %+v", h)
		}
	}
	got := search("Rome infer drop", UnverifiedDrop)
	if len(got) != 1 || got[0].Name != "Sunny Hostel Rome" || got[0].PropertyType != "hostel" {
		t.Fatalf("hostel/drop = %+v, want only the inferred hostel", got)
	}
}
