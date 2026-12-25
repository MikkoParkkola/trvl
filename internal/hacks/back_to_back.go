package hacks

import (
	"context"
	"fmt"
	"sync"
)

// backToBackOverlapDays is the offset for the dummy return leg of each
// overlapping round-trip. 14 days is long enough to trigger the cheaper
// long-stay round-trip pricing that makes back-to-back work.
const backToBackOverlapDays = 14

// comboMinSavingsRatio is the minimum relative saving (5%) to flag a hack.
const comboMinSavingsRatio = 0.05

// detectBackToBack suggests the back-to-back ticketing strategy for frequent
// travellers on the same route.
//
// When possible it prices the two overlapping round trips. If either search
// fails it falls back to the advisory message.
func detectBackToBack(ctx context.Context, in DetectorInput) []Hack {
	// Only fire when there's a return date (user is booking round-trip).
	if !in.valid() || in.ReturnDate == "" {
		return nil
	}
	if in.Date == "" {
		return nil
	}

	// Calculate trip duration — only suggest for short trips (1-14 days)
	// where business-style back-to-back is common.
	depart, err1 := parseDate(in.Date)
	ret, err2 := parseDate(in.ReturnDate)
	if err1 != nil || err2 != nil {
		return nil
	}
	nights := int(ret.Sub(depart).Hours() / 24)
	if nights < 1 || nights > 14 {
		return nil
	}

	// Try live price comparison. Fall back to advisory on failure.
	if hack, ok := backToBackLivePrices(ctx, in); ok {
		return withLoyaltyBackToBackNote(hack, in.Loyalty)
	}

	return withLoyaltyBackToBackNote(backToBackAdvisory(in), in.Loyalty)
}

// withLoyaltyBackToBackNote enriches back-to-back hacks with a loyalty-aware
// risk when the traveller collects miles. The trick discards return legs, which
// forfeits the qualifying miles/segments those legs would have earned — a cost
// that matters specifically to status chasers and is invisible to travellers
// with no programme. With no loyalty signal the hacks are returned unchanged
// (no regression).
func withLoyaltyBackToBackNote(hacks []Hack, loyalty LoyaltyProfile) []Hack {
	if !loyalty.HasLoyalty() {
		return hacks
	}
	note := "Discarded return legs earn no qualifying miles/segments — weigh against your status goals"
	if loyalty.NearStatus {
		note = "You are near a status threshold: discarding return legs forfeits the qualifying miles/segments they would earn — a mileage run may serve status better"
	}
	for i := range hacks {
		hacks[i].Risks = append(hacks[i].Risks, note)
	}
	return hacks
}

// backToBackLivePrices returns a priced hack when the two overlapping round
// trips cost less than the user's trip. Returns (nil, false) when a search
// fails.
func backToBackLivePrices(ctx context.Context, in DetectorInput) ([]Hack, bool) {
	origin := in.Origin
	dest := in.Destination
	departDate := in.Date
	returnDate := in.ReturnDate
	if !in.priceable() {
		return nil, false
	}

	// Dummy return dates for the overlapping round-trips.
	rtFromOriginDummyReturn := addDays(departDate, backToBackOverlapDays)
	rtFromDestDummyReturn := addDays(returnDate, backToBackOverlapDays)
	if rtFromOriginDummyReturn == "" || rtFromDestDummyReturn == "" {
		return nil, false
	}

	// Overlapping round trips: one from the origin, one from the destination.
	var rtOriginPrice, rtDestPrice float64
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		rtOriginPrice = in.fare(ctx, origin, dest, departDate, rtFromOriginDummyReturn)
	}()
	go func() {
		defer wg.Done()
		rtDestPrice = in.fare(ctx, dest, origin, returnDate, rtFromDestDummyReturn)
	}()
	wg.Wait()

	price := in.total([]float64{rtOriginPrice, rtDestPrice}, nil)
	if price == 0 {
		return nil, false
	}
	if !in.saves(price, in.NaivePrice*comboMinSavingsRatio) {
		return nil, true // searches succeeded but no savings — suppress advisory too
	}

	currency := in.target()
	hack := Hack{
		Type:  "back_to_back",
		Title: "Two overlapping round trips cost less than this trip",
		Description: fmt.Sprintf(
			"Two overlapping round-trips cost %s %.0f + %.0f = %.0f; the trip as searched is %.0f.",
			currency, rtOriginPrice, rtDestPrice, price, in.NaivePrice,
		),
		Price:    price,
		Currency: currency,
		Steps: []string{
			fmt.Sprintf("Book round-trip A: %s->%s %s, return %s (%s %.0f) — use outbound only",
				origin, dest, departDate, rtFromOriginDummyReturn, currency, rtOriginPrice),
			fmt.Sprintf("Book round-trip B: %s->%s %s, return %s (%s %.0f) — use outbound only",
				dest, origin, returnDate, rtFromDestDummyReturn, currency, rtDestPrice),
			"Discard both return legs — the round-trip discount more than compensates",
		},
		Risks: []string{
			"Unused return legs waste carbon (ethical consideration)",
			"Airlines may flag accounts with systematic no-shows on returns",
			"Book on different booking references to avoid pattern detection",
		},
		Citations: []string{
			googleFlightsURL(dest, origin, departDate),
			googleFlightsURL(origin, dest, returnDate),
		},
	}

	return []Hack{hack}, true
}

// backToBackAdvisory returns the original advisory-only hack with no prices.
// Currency is normalized to the requested target even though no amount is
// converted (there is nothing to convert — Savings is 0).
func backToBackAdvisory(in DetectorInput) []Hack {
	return []Hack{{
		Type:  "back_to_back",
		Title: "Frequent route? Back-to-back round-trips beat one-ways",
		Description: fmt.Sprintf(
			"If you travel %s↔%s regularly, buying two overlapping round-trips "+
				"(outbound trip 1 + outbound trip 2, discard both returns) is often "+
				"cheaper than individual one-ways because airlines discount returns.",
			in.Origin, in.Destination),
		Savings:  0, // advisory — no concrete savings estimate
		Currency: in.target(),
		Steps: []string{
			fmt.Sprintf("For your next 2 trips %s→%s:", in.Origin, in.Destination),
			"Ticket A: round-trip starting from " + in.Origin + " (use outbound only)",
			"Ticket B: round-trip starting from " + in.Destination + " (use outbound only)",
			"Each ticket's return leg is unused — but the round-trip price is cheaper than one-way",
			"Also exploits Saturday-night-stay discounting if trips span weekends",
		},
		Risks: []string{
			"Unused return legs waste carbon (ethical consideration)",
			"Airlines may flag accounts with systematic no-shows on returns",
			"Book on different booking references to avoid pattern detection",
		},
	}}
}
