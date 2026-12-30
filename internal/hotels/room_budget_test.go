package hotels

import (
	"context"
	"reflect"
	"slices"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/models"
)

// rejectingConv converts within one currency only; it rejects every
// cross-currency pair, standing in for an unavailable rate source.
func rejectingConv(amount float64, from, to string) (float64, bool) {
	if from == to {
		return amount, true
	}
	return 0, false
}

// eurUsdConv converts EUR<->USD at 1 EUR = 1.1 USD and passes same-currency
// through. Used to prove the SAME pair classifies differently only by amount.
func eurUsdConv(amount float64, from, to string) (float64, bool) {
	if from == to {
		return amount, true
	}
	switch {
	case from == "EUR" && to == "USD":
		return amount * 1.1, true
	case from == "USD" && to == "EUR":
		return amount / 1.1, true
	}
	return 0, false
}

// mustNotCallConv fails the test if the converter is invoked at all — proves a
// same-currency comparison short-circuits before any rate lookup.
func mustNotCallConv(t *testing.T) currencyConvFn {
	return func(amount float64, from, to string) (float64, bool) {
		t.Helper()
		t.Fatalf("converter called for %s->%s; same-currency must short-circuit", from, to)
		return 0, false
	}
}

func roomLevel(name string, nightly float64, cur string) models.Room {
	incl := true
	return models.Room{
		Name:              name,
		NightlyPrice:      nightly,
		Currency:          cur,
		PriceBasis:        models.PriceBasisRoomNightly,
		PriceConfidence:   models.PriceConfidenceRoomLevel,
		TaxesFeesIncluded: &incl,
	}
}

func TestClassifyRoomBudget_WithinOverNotCompared(t *testing.T) {
	cap := 200.0
	if got := classifyRoomBudget(roomLevel("cheap", 150, "EUR"), cap, "EUR", 1, rejectingConv); got != budgetWithin {
		t.Errorf("within room: got %q want %q", got, budgetWithin)
	}
	if got := classifyRoomBudget(roomLevel("dear", 250, "EUR"), cap, "EUR", 1, rejectingConv); got != budgetOver {
		t.Errorf("over room: got %q want %q", got, budgetOver)
	}
	foreign := roomLevel("foreign", 150, "GBP")
	if got := classifyRoomBudget(foreign, cap, "EUR", 1, rejectingConv); got != budgetNotCompared {
		t.Errorf("unconvertible room: got %q want %q", got, budgetNotCompared)
	}
}

// The displayed basis decides which price field is read. A nightly-basis room
// whose NightlyPrice fits but whose (ignored) TotalPrice is huge must be within;
// a total-basis room whose TotalPrice is huge but whose (ignored) NightlyPrice
// is tiny must be over. An impl that grabs "the first nonzero price" fails one.
func TestClassifyRoomBudget_UsesDisplayedBasisNotFirstNonzero(t *testing.T) {
	incl := true
	nightlyBasis := models.Room{
		Name: "nightly", NightlyPrice: 150, TotalPrice: 9999, Currency: "EUR",
		PriceBasis: models.PriceBasisRoomNightly, PriceConfidence: models.PriceConfidenceRoomLevel,
		TaxesFeesIncluded: &incl,
	}
	if got := classifyRoomBudget(nightlyBasis, 200, "EUR", 3, rejectingConv); got != budgetWithin {
		t.Errorf("nightly basis must read NightlyPrice: got %q want within", got)
	}
	totalBasis := models.Room{
		Name: "total", NightlyPrice: 1, TotalPrice: 9999, Currency: "EUR",
		PriceBasis: models.PriceBasisTaxInclusiveTotal, PriceConfidence: models.PriceConfidenceVerified,
		TaxesFeesIncluded: &incl,
	}
	if got := classifyRoomBudget(totalBasis, 200, "EUR", 3, rejectingConv); got != budgetOver {
		t.Errorf("total basis must read TotalPrice: got %q want over", got)
	}
}

// Exact inclusive boundary in integer minor units: 19.90 * 3 = 59.70 is within;
// 59.71 is one cent over; a nightly rate exactly at the cap is within.
func TestClassifyRoomBudget_InclusiveBoundaryMinorUnits(t *testing.T) {
	incl := true
	total := models.Room{
		Name: "boundary", TotalPrice: 59.70, Currency: "EUR",
		PriceBasis: models.PriceBasisTaxInclusiveTotal, PriceConfidence: models.PriceConfidenceVerified,
		TaxesFeesIncluded: &incl,
	}
	if got := classifyRoomBudget(total, 19.90, "EUR", 3, rejectingConv); got != budgetWithin {
		t.Errorf("exact-boundary stay total: got %q want within", got)
	}
	total.TotalPrice = 59.71
	if got := classifyRoomBudget(total, 19.90, "EUR", 3, rejectingConv); got != budgetOver {
		t.Errorf("one cent over stay total: got %q want over", got)
	}
	atCap := roomLevel("atcap", 19.90, "EUR")
	if got := classifyRoomBudget(atCap, 19.90, "EUR", 1, rejectingConv); got != budgetWithin {
		t.Errorf("nightly exactly at cap: got %q want within", got)
	}
}

func TestClassifyRoomBudget_StayTotalNeedsNights(t *testing.T) {
	incl := true
	total := models.Room{
		Name: "total", TotalPrice: 400, Currency: "EUR",
		PriceBasis: models.PriceBasisTaxInclusiveTotal, PriceConfidence: models.PriceConfidenceVerified,
		TaxesFeesIncluded: &incl,
	}
	if got := classifyRoomBudget(total, 200, "EUR", 0, rejectingConv); got != budgetNotCompared {
		t.Errorf("stay total with unknown nights: got %q want not_compared", got)
	}
	if got := classifyRoomBudget(roomLevel("nightly", 150, "EUR"), 200, "EUR", 0, rejectingConv); got != budgetWithin {
		t.Errorf("nightly rate with unknown nights: got %q want within", got)
	}
}

// Fee handling: explicit pre-tax with unknown fees -> not_compared; explicit
// pre-tax + known fees that keep it under cap -> within; + known fees over cap
// -> over; unknown inclusivity (nil) -> not_compared (cannot confirm all-in).
func TestClassifyRoomBudget_Fees(t *testing.T) {
	excl := false
	base := func() models.Room {
		return models.Room{
			Name: "x", NightlyPrice: 150, Currency: "EUR",
			PriceBasis: models.PriceBasisRoomNightly, PriceConfidence: models.PriceConfidenceRoomLevel,
			TaxesFeesIncluded: &excl,
		}
	}
	unknownFees := base()
	if got := classifyRoomBudget(unknownFees, 200, "EUR", 1, rejectingConv); got != budgetNotCompared {
		t.Errorf("explicit pre-tax, unknown fees: got %q want not_compared", got)
	}
	knownWithin := base()
	knownWithin.TaxesAndFees = 30 // 150+30=180 <= 200
	if got := classifyRoomBudget(knownWithin, 200, "EUR", 1, rejectingConv); got != budgetWithin {
		t.Errorf("pre-tax + known fees within cap: got %q want within", got)
	}
	knownOver := base()
	knownOver.TaxesAndFees = 60 // 150+60=210 > 200
	if got := classifyRoomBudget(knownOver, 200, "EUR", 1, rejectingConv); got != budgetOver {
		t.Errorf("pre-tax + known fees over cap: got %q want over", got)
	}
	// Unknown inclusivity (nil) cannot be confirmed all-in -> not_compared, even
	// though the bare amount is under cap. Honest: we will not claim a fit we
	// cannot confirm the traveller will actually pay.
	nilIncl := models.Room{
		Name: "nil", NightlyPrice: 150, Currency: "EUR",
		PriceBasis: models.PriceBasisRoomNightly, PriceConfidence: models.PriceConfidenceRoomLevel,
	}
	if got := classifyRoomBudget(nilIncl, 200, "EUR", 1, rejectingConv); got != budgetNotCompared {
		t.Errorf("unknown inclusivity: got %q want not_compared", got)
	}
}

// Degenerate inputs are never within: a zero/missing displayed price, an empty
// room currency, or an empty cap currency.
func TestClassifyRoomBudget_DegenerateInputsNotCompared(t *testing.T) {
	zeroNightly := roomLevel("zero", 0, "EUR")
	if got := classifyRoomBudget(zeroNightly, 200, "EUR", 1, rejectingConv); got != budgetNotCompared {
		t.Errorf("zero nightly price: got %q want not_compared", got)
	}
	incl := true
	zeroTotal := models.Room{
		Name: "zerototal", TotalPrice: 0, Currency: "EUR",
		PriceBasis: models.PriceBasisTaxInclusiveTotal, PriceConfidence: models.PriceConfidenceVerified,
		TaxesFeesIncluded: &incl,
	}
	if got := classifyRoomBudget(zeroTotal, 200, "EUR", 3, rejectingConv); got != budgetNotCompared {
		t.Errorf("zero stay total: got %q want not_compared", got)
	}
	noCur := roomLevel("nocur", 150, "")
	if got := classifyRoomBudget(noCur, 200, "EUR", 1, rejectingConv); got != budgetNotCompared {
		t.Errorf("empty room currency: got %q want not_compared", got)
	}
	if got := classifyRoomBudget(roomLevel("x", 150, "EUR"), 200, "", 1, rejectingConv); got != budgetNotCompared {
		t.Errorf("empty cap currency: got %q want not_compared", got)
	}
}

// A lead-in basis disqualifies on its own: this fixture has VERIFIED provenance
// and explicit inclusive fees, so only the lead_in basis can make it not_compared.
func TestClassifyRoomBudget_LeadInBasisAloneDisqualifies(t *testing.T) {
	incl := true
	lead := models.Room{
		Name: "teaser", NightlyPrice: 100, Currency: "EUR",
		PriceBasis: models.PriceBasisLeadIn, PriceConfidence: models.PriceConfidenceVerified,
		TaxesFeesIncluded: &incl,
	}
	if got := classifyRoomBudget(lead, 200, "EUR", 1, rejectingConv); got != budgetNotCompared {
		t.Errorf("lead-in basis: got %q want not_compared", got)
	}
	unverified := roomLevel("u", 100, "EUR")
	unverified.PriceConfidence = models.PriceConfidenceUnverified
	if got := classifyRoomBudget(unverified, 200, "EUR", 1, rejectingConv); got != budgetNotCompared {
		t.Errorf("unverified provenance: got %q want not_compared", got)
	}
}

// Same currency must never invoke the converter.
func TestClassifyRoomBudget_SameCurrencyShortCircuits(t *testing.T) {
	r := roomLevel("same", 150, "EUR")
	if got := classifyRoomBudget(r, 200, "EUR", 1, mustNotCallConv(t)); got != budgetWithin {
		t.Errorf("same-currency: got %q want within", got)
	}
}

// Convertibility is decided by the converter, not the pair: the SAME EUR->USD
// quote is within under an accepting converter and not_compared under one that
// rejects it.
func TestClassifyRoomBudget_ConvertibilityFromConverterNotPair(t *testing.T) {
	r := roomLevel("eur", 150, "EUR") // 150 EUR -> 165 USD, cap 200 USD
	if got := classifyRoomBudget(r, 200, "USD", 1, eurUsdConv); got != budgetWithin {
		t.Errorf("accepting converter: got %q want within", got)
	}
	if got := classifyRoomBudget(r, 200, "USD", 1, rejectingConv); got != budgetNotCompared {
		t.Errorf("rejecting converter, same quote+pair: got %q want not_compared", got)
	}
	over := roomLevel("eur2", 200, "EUR") // 200 EUR -> 220 USD > 200
	if got := classifyRoomBudget(over, 200, "USD", 1, eurUsdConv); got != budgetOver {
		t.Errorf("accepting converter over cap: got %q want over", got)
	}
}

// Ordering: an uncomparable room placed FIRST must still end last, behind both
// within and over. Distinct per-tier counts prove the summary counters are not
// swapped.
func TestApplyRoomBudget_OrdersAndSummarizes(t *testing.T) {
	foreign := func(name string) models.Room {
		return models.Room{Name: name, NightlyPrice: 100, Currency: "GBP",
			PriceBasis: models.PriceBasisRoomNightly, PriceConfidence: models.PriceConfidenceRoomLevel}
	}
	rooms := []models.Room{
		foreign("nc1"), // uncomparable, placed first on purpose
		roomLevel("over1", 250, "EUR"),
		roomLevel("within1", 150, "EUR"),
		roomLevel("within2", 160, "EUR"),
		foreign("nc2"),
		foreign("nc3"),
	}
	got, sum := applyRoomBudget(rooms, 200, "EUR", 1, rejectingConv)
	if len(got) != 6 {
		t.Fatalf("room count changed: %d", len(got))
	}
	order := []string{got[0].Name, got[1].Name, got[2].Name, got[3].Name, got[4].Name, got[5].Name}
	want := []string{"within1", "within2", "over1", "nc1", "nc2", "nc3"}
	if !reflect.DeepEqual(order, want) {
		t.Errorf("order = %v, want %v", order, want)
	}
	if got[0].BudgetStatus != budgetWithin || got[2].BudgetStatus != budgetOver || got[3].BudgetStatus != budgetNotCompared {
		t.Errorf("statuses not stamped by tier: %q %q %q", got[0].BudgetStatus, got[2].BudgetStatus, got[3].BudgetStatus)
	}
	if sum.within != 2 || sum.over != 1 || sum.notCompared != 3 || sum.comparable != 3 {
		t.Errorf("summary = %+v, want within2 over1 notCompared3 comparable3", sum)
	}
}

func TestApplyRoomBudget_NoCapLeavesListUnchanged(t *testing.T) {
	rooms := []models.Room{roomLevel("b", 250, "EUR"), roomLevel("a", 150, "EUR")}
	snapshot := append([]models.Room(nil), rooms...)
	got, sum := applyRoomBudget(rooms, 0, "EUR", 1, rejectingConv)
	if !reflect.DeepEqual(got, snapshot) {
		t.Errorf("no-cap result differs from input:\n got %+v\n want %+v", got, snapshot)
	}
	if (sum != budgetSummary{}) {
		t.Errorf("summary non-zero with no cap: %+v", sum)
	}
}

// Copy-before-mutate on BOTH an already-tier-ordered input and a mixed one:
// the caller's slice must be byte-for-byte unchanged (no reorder, no stamp).
func TestApplyRoomBudget_CopiesBeforeMutating(t *testing.T) {
	cases := map[string][]models.Room{
		"already-ordered": {roomLevel("within", 150, "EUR"), roomLevel("over", 250, "EUR")},
		"mixed":           {roomLevel("over", 250, "EUR"), roomLevel("within", 150, "EUR")},
	}
	for name, rooms := range cases {
		snapshot := append([]models.Room(nil), rooms...)
		_, _ = applyRoomBudget(rooms, 200, "EUR", 1, rejectingConv)
		if !reflect.DeepEqual(rooms, snapshot) {
			t.Errorf("%s: caller slice mutated:\n got %+v\n want %+v", name, rooms, snapshot)
		}
	}
}

// Stability: within a tier the incoming order (12054's match/fit/price order) is
// kept even when it is NOT ascending price. Tiers are interleaved in the input.
func TestApplyRoomBudget_StablePreservesWithinTierOrder(t *testing.T) {
	foreign := func(name string) models.Room {
		return models.Room{Name: name, NightlyPrice: 100, Currency: "GBP",
			PriceBasis: models.PriceBasisRoomNightly, PriceConfidence: models.PriceConfidenceRoomLevel}
	}
	rooms := []models.Room{
		roomLevel("within-expensive", 190, "EUR"), // higher price first within tier
		foreign("nc-first"),
		roomLevel("over-first", 260, "EUR"), // higher price first within over tier
		roomLevel("within-cheap", 120, "EUR"),
		foreign("nc-second"),
		roomLevel("over-second", 250, "EUR"),
	}
	got, _ := applyRoomBudget(rooms, 200, "EUR", 1, rejectingConv)
	var order []string
	for _, r := range got {
		order = append(order, r.Name)
	}
	// Each tier keeps its input order (not sorted by price); not_compared trails.
	want := []string{"within-expensive", "within-cheap", "over-first", "over-second", "nc-first", "nc-second"}
	if !reflect.DeepEqual(order, want) {
		t.Errorf("stable order broken: got %v want %v", order, want)
	}
}

// --- ApplyRoomBudgetToHotels: wiring over a hotel list ---
// Same-currency throughout so the real trustConverter is never invoked (the
// evaluator short-circuits equal currencies), keeping these offline.

func TestApplyRoomBudgetToHotels_EmptyCurrencyUsesHotelCurrency(t *testing.T) {
	// No --currency is the default CLI case: an empty cap currency must fall back
	// to the hotel's own currency, mirroring the hotel-level cap filter, so rooms
	// are still tiered (within first) rather than silently left unchecked.
	h := &models.HotelResult{Name: "Grand", Currency: "USD", RoomTypes: []models.Room{
		roomLevel("over", 150, "USD"),
		roomLevel("within", 80, "USD"),
	}}
	ApplyRoomBudgetToHotels(context.Background(), []*models.HotelResult{h}, 100, "", 1)
	if h.RoomTypes[0].Name != "within" || h.RoomTypes[0].BudgetStatus != budgetWithin {
		t.Fatalf("within room must sort first and be marked within: %q/%q", h.RoomTypes[0].Name, h.RoomTypes[0].BudgetStatus)
	}
	if h.RoomTypes[1].BudgetStatus != budgetOver {
		t.Fatalf("second room status: %q", h.RoomTypes[1].BudgetStatus)
	}
	if h.BudgetNotice != "" {
		t.Fatalf("a within room means no notice, got %q", h.BudgetNotice)
	}
}

func TestApplyRoomBudgetToHotels_NoneWithinNotice(t *testing.T) {
	h := &models.HotelResult{Name: "Pricey", Currency: "USD", RoomTypes: []models.Room{
		roomLevel("a", 150, "USD"), roomLevel("b", 200, "USD"),
	}}
	ApplyRoomBudgetToHotels(context.Background(), []*models.HotelResult{h}, 100, "USD", 1)
	if want := "No room could be confirmed within your limit of 100 USD/night."; h.BudgetNotice != want {
		t.Fatalf("notice:\n got %q\nwant %q", h.BudgetNotice, want)
	}
	if !slices.Contains(h.PriceWarnings, models.PriceWarningNoRoomWithinBudget) {
		t.Fatalf("want no_room_within_budget, got %v", h.PriceWarnings)
	}
	if slices.Contains(h.PriceWarnings, models.PriceWarningRoomsNotPriceChecked) {
		t.Fatalf("no not-checked warning expected, got %v", h.PriceWarnings)
	}
}

func TestApplyRoomBudgetToHotels_AllNotComparedNotice(t *testing.T) {
	unknown := roomLevel("x", 80, "USD")
	unknown.TaxesFeesIncluded = nil // unknown inclusivity -> not_compared
	h := &models.HotelResult{Name: "Mystery", Currency: "USD", RoomTypes: []models.Room{unknown}}
	ApplyRoomBudgetToHotels(context.Background(), []*models.HotelResult{h}, 100, "USD", 1)
	if h.BudgetNotice != "The cap could not be checked for these rooms." {
		t.Fatalf("notice got %q", h.BudgetNotice)
	}
	if !slices.Contains(h.PriceWarnings, models.PriceWarningRoomsNotPriceChecked) {
		t.Fatalf("want rooms_not_price_checked, got %v", h.PriceWarnings)
	}
}

func TestApplyRoomBudgetToHotels_ClearsStaleStateIncludingEmptyHotel(t *testing.T) {
	h := &models.HotelResult{
		Name: "Reused", Currency: "USD",
		BudgetNotice:  "No room could be confirmed within your limit of 50 USD/night.",
		PriceWarnings: []string{models.PriceWarningNoRoomWithinBudget, "mixed_source_currencies"},
		RoomTypes:     []models.Room{roomLevel("ok", 80, "USD")},
	}
	empty := &models.HotelResult{
		Name: "Empty", Currency: "USD",
		BudgetNotice:  "stale",
		PriceWarnings: []string{models.PriceWarningRoomsNotPriceChecked},
	}
	// Includes a nil pointer: must be skipped without panic.
	ApplyRoomBudgetToHotels(context.Background(), []*models.HotelResult{h, nil, empty}, 100, "USD", 1)
	if h.BudgetNotice != "" || slices.Contains(h.PriceWarnings, models.PriceWarningNoRoomWithinBudget) {
		t.Fatalf("stale state not cleared: notice=%q warn=%v", h.BudgetNotice, h.PriceWarnings)
	}
	if !slices.Contains(h.PriceWarnings, "mixed_source_currencies") {
		t.Fatalf("unrelated warning dropped: %v", h.PriceWarnings)
	}
	if empty.BudgetNotice != "" || len(empty.PriceWarnings) != 0 {
		t.Fatalf("empty hotel stale state not cleared: notice=%q warn=%v", empty.BudgetNotice, empty.PriceWarnings)
	}
}

func TestApplyRoomBudgetToHotels_NoCapIsNoOp(t *testing.T) {
	rooms := []models.Room{roomLevel("a", 80, "USD")}
	h := &models.HotelResult{Name: "Z", Currency: "USD", RoomTypes: rooms}
	ApplyRoomBudgetToHotels(context.Background(), []*models.HotelResult{h}, 0, "USD", 1)
	if h.RoomTypes[0].BudgetStatus != "" || h.BudgetNotice != "" {
		t.Fatalf("cap<=0 must not tier: status=%q notice=%q", h.RoomTypes[0].BudgetStatus, h.BudgetNotice)
	}
}

func TestClassifyRoomBudget_PropertyLevelNotCompared(t *testing.T) {
	r := roomLevel("x", 50, "USD") // well within the cap otherwise
	r.MatchConfidence = models.RoomInventoryMatchPropertyLevelOnly
	if got := classifyRoomBudget(r, 100, "USD", 1, mustNotCallConv(t)); got != budgetNotCompared {
		t.Fatalf("property-level match must be not_compared, got %q", got)
	}
}

// Proves the MCP drill-down shape (RoomType) tiers through the shared evaluator,
// using the shapes roomTypeToModelRoom actually produces — not the synthetic
// roomLevel helper. Guards against the feature being dead on real rooms.
func TestApplyRoomTypeBudgetToHotel_RealShapes(t *testing.T) {
	incl := true
	inclusive := RoomType{Name: "incl", NightlyPrice: 90, TotalPrice: 180, Currency: "USD", TaxesFeesIncluded: &incl, MatchConfidence: models.RoomInventoryMatchSimilar}
	exclusive := RoomType{Name: "excl", NightlyPrice: 80, TotalPrice: 160, Currency: "USD", MatchConfidence: models.RoomInventoryMatchSimilar} // nil inclusivity
	prop := RoomType{Name: "prop", NightlyPrice: 50, TotalPrice: 100, Currency: "USD", TaxesFeesIncluded: &incl, MatchConfidence: models.RoomInventoryMatchPropertyLevelOnly}
	ordered, warns, notice := ApplyRoomTypeBudgetToHotel(context.Background(), []RoomType{exclusive, prop, inclusive}, nil, 100, "USD", "USD", 2)
	if ordered[0].Name != "incl" || ordered[0].BudgetStatus != budgetWithin { // 180 total <= 100*2
		t.Fatalf("inclusive within must sort first: %+v", ordered[0])
	}
	if notice != "" {
		t.Fatalf("a within room means no notice, got %q", notice)
	}
	for _, r := range ordered[1:] {
		if r.BudgetStatus != budgetNotCompared {
			t.Fatalf("%s must be not_compared, got %q", r.Name, r.BudgetStatus)
		}
	}
	if !slices.Contains(warns, models.PriceWarningRoomsNotPriceChecked) {
		t.Fatalf("want rooms_not_price_checked, got %v", warns)
	}
}

func TestApplyRoomTypeBudgetToHotel_NoCapIsNoOp(t *testing.T) {
	rooms := []RoomType{{Name: "a", NightlyPrice: 80, Currency: "USD"}}
	ordered, warns, notice := ApplyRoomTypeBudgetToHotel(context.Background(), rooms, []string{"keep"}, 0, "USD", "USD", 1)
	if ordered[0].BudgetStatus != "" || notice != "" || len(warns) != 1 {
		t.Fatalf("cap<=0 must be a no-op: status=%q notice=%q warns=%v", ordered[0].BudgetStatus, notice, warns)
	}
}

// A whole-stay fee must be folded onto a whole-stay amount, never added to one
// night's rate. 150/night x 3 = 450 + 90 stay fee = 540; cap 200/night x 3 = 600
// -> within. Adding the 90 fee to a single night (240 > 200) would wrongly read
// over. Proven via the RoomType path, which is how real pre-tax rooms arrive.
func TestFeeBasisAlignedOverMultipleNights(t *testing.T) {
	excl := false
	rt := RoomType{Name: "pretax", NightlyPrice: 150, Currency: "EUR", TaxesFeesIncluded: &excl, TaxesAndFees: 90, MatchConfidence: models.RoomInventoryMatchSimilar}
	ordered, _, notice := ApplyRoomTypeBudgetToHotel(context.Background(), []RoomType{rt}, nil, 200, "EUR", "EUR", 3)
	if ordered[0].BudgetStatus != budgetWithin {
		t.Fatalf("pre-tax stay fee folded wrong: got %q want within", ordered[0].BudgetStatus)
	}
	if notice != "" {
		t.Fatalf("a within room means no notice, got %q", notice)
	}
	// With no night count a stay total cannot be judged -> not_compared.
	undated, _, _ := ApplyRoomTypeBudgetToHotel(context.Background(), []RoomType{rt}, nil, 200, "EUR", "EUR", 0)
	if undated[0].BudgetStatus != budgetNotCompared {
		t.Fatalf("pre-tax fee with no nights: got %q want not_compared", undated[0].BudgetStatus)
	}
}

// JPY has no minor unit (factor 1): whole-yen amounts compare exactly.
func TestClassifyRoomBudget_JPYBoundary(t *testing.T) {
	room := func(n float64) models.Room { return roomLevel("jpy", n, "JPY") }
	if got := classifyRoomBudget(room(15000), 15000, "JPY", 1, mustNotCallConv(t)); got != budgetWithin {
		t.Errorf("JPY at cap: got %q want within", got)
	}
	if got := classifyRoomBudget(room(15001), 15000, "JPY", 1, mustNotCallConv(t)); got != budgetOver {
		t.Errorf("JPY one yen over: got %q want over", got)
	}
}

// A converted amount fractionally over the cap stays over (rounded up), while an
// exact conversion at the cap is within.
func TestClassifyRoomBudget_ConvertedNearCap(t *testing.T) {
	// 90.91 EUR * 1.1 = 100.001 USD -> just over a 100 USD cap -> over.
	over := roomLevel("eur", 90.91, "EUR")
	if got := classifyRoomBudget(over, 100, "USD", 1, eurUsdConv); got != budgetOver {
		t.Errorf("converted 100.001 vs cap 100: got %q want over", got)
	}
	// 90.90 EUR * 1.1 = 99.99 USD -> within.
	within := roomLevel("eur", 90.90, "EUR")
	if got := classifyRoomBudget(within, 100, "USD", 1, eurUsdConv); got != budgetWithin {
		t.Errorf("converted 99.99 vs cap 100: got %q want within", got)
	}
}

// A nil converter cannot confirm a cross-currency price -> not_compared, never a panic.
func TestClassifyRoomBudget_NilConverter(t *testing.T) {
	if got := classifyRoomBudget(roomLevel("eur", 50, "EUR"), 100, "USD", 1, nil); got != budgetNotCompared {
		t.Errorf("nil converter cross-currency: got %q want not_compared", got)
	}
}

// A tax-inclusive-total basis is judged only from TotalPrice: a producer's
// NightlyPrice under that basis can be the PRE-TAX rate (agoda_parse.go keeps the
// comparable headline nightly pre-tax), so a missing TotalPrice is not_compared,
// never the nightly read as all-in.
func TestClassifyRoomBudget_TotalBasisRequiresTotalPrice(t *testing.T) {
	incl := true
	r := models.Room{
		Name: "nopretax", NightlyPrice: 150, TotalPrice: 0, Currency: "EUR",
		PriceBasis: models.PriceBasisTaxInclusiveTotal, PriceConfidence: models.PriceConfidenceVerified,
		TaxesFeesIncluded: &incl,
	}
	if got := classifyRoomBudget(r, 200, "EUR", 1, rejectingConv); got != budgetNotCompared {
		t.Errorf("total basis without TotalPrice: got %q want not_compared", got)
	}
}

// The cap is floored to the minor unit, never rounded up: a 100.00 all-in
// nightly charge exceeds a 99.999 cap and must read over, not within.
func TestClassifyRoomBudget_SubUnitCapFlooredNotRoundedUp(t *testing.T) {
	if got := classifyRoomBudget(roomLevel("exact", 100.00, "EUR"), 99.999, "EUR", 1, rejectingConv); got != budgetOver {
		t.Errorf("100.00 vs 99.999 cap: got %q want over", got)
	}
}

// TWD and HUF are 2-decimal currencies (ISO 4217), not whole-unit: an exact
// 1000.20 quote against a 1000.20 cap is within, and one minor unit over is over.
func TestClassifyRoomBudget_TwoDecimalMinorUnits(t *testing.T) {
	for _, cur := range []string{"TWD", "HUF"} {
		if got := classifyRoomBudget(roomLevel("exact", 1000.20, cur), 1000.20, cur, 1, rejectingConv); got != budgetWithin {
			t.Errorf("%s exact match: got %q want within", cur, got)
		}
		if got := classifyRoomBudget(roomLevel("over", 1000.21, cur), 1000.20, cur, 1, rejectingConv); got != budgetOver {
			t.Errorf("%s one minor unit over: got %q want over", cur, got)
		}
	}
}

// Explicit "fees extra" wins over a tax-inclusive-total basis flag on the total
// basis too: the known whole-stay fee is added to TotalPrice, never dropped.
func TestClassifyRoomBudget_FeesExcludedWinsOnTotalBasis(t *testing.T) {
	no := false
	r := models.Room{
		Name: "feesextra", TotalPrice: 180, TaxesAndFees: 30, Currency: "EUR",
		PriceBasis: models.PriceBasisTaxInclusiveTotal, PriceConfidence: models.PriceConfidenceVerified,
		TaxesFeesIncluded: &no,
	}
	if got := classifyRoomBudget(r, 200, "EUR", 1, rejectingConv); got != budgetOver {
		t.Errorf("fees-excluded on total basis: got %q want over (180+30 fee > 200)", got)
	}
}

// A nightly-basis room with only the generic Price field set (NightlyPrice 0) is
// not_compared: the Price field may hold a stay total and is never read nightly.
func TestClassifyRoomBudget_NightlyBasisIgnoresGenericPrice(t *testing.T) {
	incl := true
	r := models.Room{
		Name: "genericonly", Price: 150, NightlyPrice: 0, Currency: "EUR",
		PriceBasis: models.PriceBasisRoomNightly, PriceConfidence: models.PriceConfidenceRoomLevel,
		TaxesFeesIncluded: &incl,
	}
	if got := classifyRoomBudget(r, 200, "EUR", 1, rejectingConv); got != budgetNotCompared {
		t.Errorf("nightly basis with only Price: got %q want not_compared", got)
	}
}
