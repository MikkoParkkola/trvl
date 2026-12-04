package hotels

import (
	"testing"

	"github.com/MikkoParkkola/trvl/internal/models"
)

// Two Booking.com rates for one room (#893): room-only and breakfast-included,
// at different prices, each with its own rate id. Both must survive parsing
// and reach the room's inventory options with their own id and price.
const bookingTwoRatesPage = `<html>
<script type="application/ld+json">
{"@type":"Hotel","name":"Test","makesOffer":[
 {"name":"Double Room","sku":"rate-ro","priceSpecification":{"price":"120","priceCurrency":"EUR"},"mealPlan":"Room only","cancellationPolicy":"Non-refundable"},
 {"name":"Double Room","sku":"rate-bb","priceSpecification":{"price":"145","priceCurrency":"EUR"},"mealPlan":"Breakfast included","cancellationPolicy":"Free cancellation"}
]}
</script>
</html>`

func parseTestOffers(t *testing.T, page string) []bookingRoomOffer {
	t.Helper()
	offers, err := parseBookingJSONLD(page)
	if err != nil {
		t.Fatalf("parseBookingJSONLD() error: %v", err)
	}
	return offers
}

func inventoryFor(offers []bookingRoomOffer) []models.RoomInventoryQuote {
	var opts []models.RoomInventoryQuote
	for _, o := range offers {
		room := roomTypeFromBookingOffer(o, "https://www.booking.com/hotel/x/test.html", "EUR")
		opts = appendRoomInventoryOption(opts, roomInventoryQuote(room))
	}
	return opts
}

func TestParseBookingJSONLD_KeepsDistinctRatesForOneRoom(t *testing.T) {
	offers := parseTestOffers(t, bookingTwoRatesPage)
	if len(offers) != 2 {
		t.Fatalf("offers = %d, want 2 (room-only and breakfast rates)", len(offers))
	}
	if offers[0].RateID != "rate-ro" || offers[1].RateID != "rate-bb" {
		t.Fatalf("rate ids = %q, %q; want rate-ro, rate-bb", offers[0].RateID, offers[1].RateID)
	}
}

func TestBookingTwoRatesReachInventoryOptions(t *testing.T) {
	opts := inventoryFor(parseTestOffers(t, bookingTwoRatesPage))
	if len(opts) != 2 {
		t.Fatalf("inventory options = %d, want 2", len(opts))
	}
	if opts[0].RateID != "rate-ro" || opts[0].NightlyPrice != 120 || opts[1].RateID != "rate-bb" || opts[1].NightlyPrice != 145 {
		t.Fatalf("options = %+v / %+v, want rate-ro@120 and rate-bb@145", opts[0], opts[1])
	}
}

// Equal-price rates that differ in exactly one term must all stay separate,
// so a price-only rule cannot pass.
func TestDeduplicateOffers_EqualPriceVariantsStaySeparate(t *testing.T) {
	yes, no := true, false
	cases := map[string][2]bookingRoomOffer{
		"rate id": {
			{Name: "Double Room", Price: 120, RateID: "a"},
			{Name: "Double Room", Price: 120, RateID: "b"},
		},
		"meal plan": {
			{Name: "Double Room", Price: 120, Board: "room_only"},
			{Name: "Double Room", Price: 120, Board: "breakfast"},
		},
		"cancellation": {
			{Name: "Double Room", Price: 120, FreeCancellation: &yes},
			{Name: "Double Room", Price: 120, FreeCancellation: &no},
		},
		"currency": {
			{Name: "Double Room", Price: 120, Currency: "EUR"},
			{Name: "Double Room", Price: 120, Currency: "USD"},
		},
		"total": {
			{Name: "Double Room", Price: 120, TotalPrice: 240},
			{Name: "Double Room", Price: 120, TotalPrice: 260},
		},
		"nightly": {
			{Name: "Double Room", TotalPrice: 240, NightlyPrice: 120},
			{Name: "Double Room", TotalPrice: 240, NightlyPrice: 110},
		},
		"cancellation policy": {
			{Name: "Double Room", Price: 120, CancellationPolicy: "Free cancellation"},
			{Name: "Double Room", Price: 120, CancellationPolicy: "Non-refundable"},
		},
		"refundable": {
			{Name: "Double Room", Price: 120, Refundable: &yes},
			{Name: "Double Room", Price: 120, Refundable: &no},
		},
		"breakfast": {
			{Name: "Double Room", Price: 120, BreakfastIncluded: &yes},
			{Name: "Double Room", Price: 120, BreakfastIncluded: &no},
		},
	}
	for name, pair := range cases {
		if got := deduplicateOffers(pair[:]); len(got) != 2 {
			t.Errorf("%s: got %d offers, want 2", name, len(got))
		}
	}
}

func TestDeduplicateOffers_AnonymousPriceVariantsSurviveInventory(t *testing.T) {
	offers := deduplicateOffers([]bookingRoomOffer{
		{Name: "Double Room", Price: 120, Currency: "EUR"},
		{Name: "Double Room", Price: 150, Currency: "EUR"},
	})
	opts := inventoryFor(offers)
	if len(opts) != 2 || opts[0].NightlyPrice != 120 || opts[1].NightlyPrice != 150 {
		t.Fatalf("options = %+v, want 120 and 150", opts)
	}
}

func TestDeduplicateOffers_SameRateRepeatStillCollapses(t *testing.T) {
	got := deduplicateOffers([]bookingRoomOffer{
		{Name: "Double Room", Price: 120, Board: "room_only"},
		{Name: "double room", Price: 120, Board: "room_only", Description: "Quiet room."},
	})
	if len(got) != 1 || got[0].Description != "Quiet room." {
		t.Fatalf("got %+v, want one offer with the description", got)
	}
}

// A more detailed repeat fills gaps; it never wipes a known id or price.
func TestDeduplicateOffers_MergeKeepsKnownFields(t *testing.T) {
	got := deduplicateOffers([]bookingRoomOffer{
		{Name: "Double Room", Price: 120, RateID: "a"},
		{Name: "Double Room", Description: "Quiet room."},
	})
	if len(got) != 1 || got[0].RateID != "a" || got[0].Price != 120 || got[0].Description != "Quiet room." {
		t.Fatalf("got %+v, want one offer with id a, price 120 and the description", got)
	}
}

// A repeat that omits a term the earlier copy carries is still the same rate.
func TestDeduplicateOffers_SameRateIDMissingTermMerges(t *testing.T) {
	yes := true
	got := deduplicateOffers([]bookingRoomOffer{
		{Name: "Double Room", Price: 120, RateID: "a", FreeCancellation: &yes},
		{Name: "Double Room", Price: 120, RateID: "a", Board: "breakfast"},
	})
	if len(got) != 1 || got[0].Board != "breakfast" || got[0].FreeCancellation == nil || !*got[0].FreeCancellation {
		t.Fatalf("got %+v, want one merged offer", got)
	}
}

// A partial offer that fits two known rates is ambiguous: kept apart rather
// than merged into whichever came first.
func TestDeduplicateOffers_AmbiguousPartialStaysSeparate(t *testing.T) {
	got := deduplicateOffers([]bookingRoomOffer{
		{Name: "Double Room", Price: 120, RateID: "a"},
		{Name: "Double Room", Price: 145, RateID: "b"},
		{Name: "Double Room", Description: "Quiet room."},
	})
	if len(got) != 3 || got[0].Description != "" || got[1].Description != "" ||
		got[0].RateID != "a" || got[0].Price != 120 || got[1].RateID != "b" || got[1].Price != 145 {
		t.Fatalf("got %+v, want the partial offer kept separate and neither rate changed", got)
	}
}

// The same holds when the partial offer sits between the two rates on the
// page: it must not merge into the first before the second has been seen.
// Output keeps page order.
func TestDeduplicateOffers_AmbiguousPartialBetweenRates(t *testing.T) {
	got := deduplicateOffers([]bookingRoomOffer{
		{Name: "Double Room", Price: 120, RateID: "a"},
		{Name: "Double Room", Description: "Quiet room."},
		{Name: "Double Room", Price: 145, RateID: "b"},
	})
	if len(got) != 3 || got[0].RateID != "a" || got[0].Description != "" ||
		got[1].Description != "Quiet room." || got[2].RateID != "b" {
		t.Fatalf("got %+v, want rate a, the partial offer, rate b, unmerged and in page order", got)
	}
}

// Rate ids are opaque: ids differing only in letter case are different rates.
func TestDeduplicateOffers_RateIDCaseSensitive(t *testing.T) {
	got := deduplicateOffers([]bookingRoomOffer{
		{Name: "Double Room", Price: 120, RateID: "abc"},
		{Name: "Double Room", Price: 120, RateID: "ABC"},
	})
	if len(got) != 2 {
		t.Fatalf("got %d offers, want 2", len(got))
	}
}

func TestParseOfferObject_RateIDPrecedence(t *testing.T) {
	cases := []struct {
		offer map[string]any
		want  string
	}{
		{map[string]any{"name": "R", "sku": "s", "identifier": "i"}, "s"},
		{map[string]any{"name": "R", "identifier": "i", "@id": "x"}, "i"},
		{map[string]any{"name": "R", "identifier": map[string]any{"@type": "PropertyValue", "value": "pv"}}, "pv"},
		{map[string]any{"name": "R", "@id": "x"}, ""},
		{map[string]any{"name": "R", "sku": "  "}, ""},
	}
	for _, c := range cases {
		if got := parseOfferObject(c.offer).RateID; got != c.want {
			t.Errorf("RateID for %v = %q, want %q", c.offer, got, c.want)
		}
	}
}
