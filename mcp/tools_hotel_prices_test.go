package mcp

import (
	"context"
	"strings"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/hotels"
	"github.com/MikkoParkkola/trvl/internal/models"
)

// MIK-11564: hotel_prices works with Google hotel ids only, and takes the
// location that the CLI already gives the search-page fallback.

var priceArgs = map[string]any{"check_in": "2027-04-10", "check_out": "2027-04-12"}

func priceArgsWith(extra map[string]any) map[string]any {
	out := map[string]any{}
	for k, v := range priceArgs {
		out[k] = v
	}
	for k, v := range extra {
		out[k] = v
	}
	return out
}

// stubHotelPrices replaces the price lookup and records every call it gets.
func stubHotelPrices(t *testing.T) *[]hotels.HotelPriceOpts {
	t.Helper()
	var calls []hotels.HotelPriceOpts
	orig := getHotelPricesWithOptsFunc
	getHotelPricesWithOptsFunc = func(_ context.Context, opts hotels.HotelPriceOpts) (*models.HotelPriceResult, error) {
		calls = append(calls, opts)
		res := &models.HotelPriceResult{Success: true}
		res.HotelID = opts.HotelID
		res.Providers = []models.ProviderPrice{{Provider: "Booking.com", Price: 180, Currency: "EUR"}}
		return res, nil
	}
	t.Cleanup(func() { getHotelPricesWithOptsFunc = orig })
	return &calls
}

func TestHotelPricesRefusesAnotherSourcesIDWithoutAnyRequest(t *testing.T) {
	calls := stubHotelPrices(t)
	for _, id := range []string{"25277291", "flatio:98765", "4711"} {
		reply := callGroundTool(t, "hotel_prices", priceArgsWith(map[string]any{"hotel_id": id}))
		if !reply.isError {
			t.Fatalf("id %q: want an error, got a result", id)
		}
		for _, want := range []string{id, "not a Google hotel ID", "hotel_rooms", "hotel_name"} {
			if !strings.Contains(reply.errText, want) {
				t.Errorf("id %q: error %q lacks %q", id, reply.errText, want)
			}
		}
	}
	if len(*calls) != 0 {
		t.Fatalf("a price lookup was made for another source's id: %+v", *calls)
	}
}

func TestHotelPricesAcceptsEveryGoogleIDShape(t *testing.T) {
	calls := stubHotelPrices(t)
	for _, id := range []string{"/g/11b6d4_v_4", "ChIJN1t_tDeuEmsRUsoyG83frY4", "0x47c4:0x89ab"} {
		reply := callGroundTool(t, "hotel_prices", priceArgsWith(map[string]any{"hotel_id": id}))
		if reply.isError {
			t.Fatalf("id %q refused: %s", id, reply.errText)
		}
	}
	if len(*calls) != 3 {
		t.Fatalf("lookups = %d, want 3", len(*calls))
	}
}

func TestHotelPricesPassesTheLocationOnToTheFallback(t *testing.T) {
	calls := stubHotelPrices(t)
	reply := callGroundTool(t, "hotel_prices", priceArgsWith(map[string]any{"hotel_id": "/g/11b6d4_v_4", "location": "Hotel Sacher Vienna"}))
	if reply.isError {
		t.Fatalf("isError: %s", reply.errText)
	}
	if len(*calls) != 1 || (*calls)[0].Location != "Hotel Sacher Vienna" || (*calls)[0].HotelID != "/g/11b6d4_v_4" {
		t.Fatalf("lookup options = %+v, want the id and the location", *calls)
	}
}

func TestHotelPricesWithoutALocationStillWorks(t *testing.T) {
	calls := stubHotelPrices(t)
	reply := callGroundTool(t, "hotel_prices", priceArgsWith(map[string]any{"hotel_id": "/g/11b6d4_v_4"}))
	if reply.isError || len(*calls) != 1 || (*calls)[0].Location != "" {
		t.Fatalf("isError %v, calls %+v", reply.isError, *calls)
	}
}

func TestHotelPricesToolSaysWhichIDsAndWhenToGiveALocation(t *testing.T) {
	tool := hotelPricesTool()
	if _, ok := tool.InputSchema.Properties["location"]; !ok {
		t.Fatal("hotel_prices has no location input")
	}
	for _, want := range []string{"Google", "hotel_rooms"} {
		if !strings.Contains(tool.Description, want) {
			t.Errorf("description lacks %q: %s", want, tool.Description)
		}
	}
	if d := tool.InputSchema.Properties["location"].Description; !strings.Contains(d, "name") {
		t.Errorf("location description does not say what to give: %q", d)
	}
	for _, p := range tool.InputSchema.Required {
		if p == "location" {
			t.Error("location must stay optional")
		}
	}
}

func TestHotelSuggestionsNameOnlyGoogleIDs(t *testing.T) {
	result := &models.HotelSearchResult{Success: true, Count: 3, Hotels: []models.HotelResult{
		{Name: "Booking Row", HotelID: "5551212", Rating: 9.4, ReviewCount: 500, Price: 120},
		{Name: "Airbnb Row", HotelID: "25277291", Rating: 9.6, ReviewCount: 300, Price: 90},
		{Name: "Google Row", HotelID: "/g/11b6d4_v_4", Rating: 9.2, ReviewCount: 200, Price: 150},
	}}
	got := hotelSuggestions(result, hotels.HotelSearchOptions{CheckIn: "2027-04-10", CheckOut: "2027-04-12"})
	var priced, reviewed bool
	for _, s := range got {
		if s.Action == "hotel_reviews" && s.Params["hotel_id"] == "/g/11b6d4_v_4" {
			reviewed = true
		}
		if s.Action != "hotel_prices" && s.Action != "hotel_reviews" {
			continue
		}
		id, _ := s.Params["hotel_id"].(string)
		if !models.IsGoogleHotelID(id) {
			t.Errorf("%s suggested for the id %q, which is not a Google hotel id", s.Action, id)
		}
		if s.Action == "hotel_prices" && id == "/g/11b6d4_v_4" {
			priced = true
			if s.Params["location"] != "Google Row" {
				t.Errorf("hotel_prices suggestion lacks the hotel name as location: %v", s.Params)
			}
		}
	}
	if !priced {
		t.Error("the Google row is not suggested for hotel_prices although it qualifies")
	}
	if !reviewed {
		t.Error("the Google row is not suggested for hotel_reviews although it qualifies")
	}
}

func TestCompareHotelsPromptSendsOnlyGoogleIDsToHotelPrices(t *testing.T) {
	res, err := promptCompareHotels(map[string]any{"location": "Vienna", "check_in": "2027-04-10", "check_out": "2027-04-12"})
	if err != nil {
		t.Fatal(err)
	}
	text := res.Messages[0].Content.Text
	for _, want := range []string{"hotel_prices", "Google hotel_id", "/g/"} {
		if !strings.Contains(text, want) {
			t.Errorf("prompt lacks %q", want)
		}
	}
}
