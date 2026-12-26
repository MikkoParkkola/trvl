package flights

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sort"
	"strings"

	"github.com/MikkoParkkola/trvl/internal/logredact"

	"github.com/MikkoParkkola/trvl/internal/batchexec"
	"github.com/MikkoParkkola/trvl/internal/flights/afklm"
	"github.com/MikkoParkkola/trvl/internal/models"
)

// searchNativeRoundTrip queries providers that price a return trip as a single
// native fare (Skiplagged today) and returns only genuine round-trip itineraries
// (FareRoundTrip, both legs present). It is rate-conscious: the composer has
// already suppressed the one-way Skiplagged leg searches via the passed-in ctx,
// so this is the *only* Skiplagged call for the whole round-trip search. Prices
// are normalised to target so they sort against the composed pairs like-for-like.
// A disabled or ineligible provider yields no results and no status, leaving the
// composition-only behaviour byte-unchanged.
// nativeSkiplagged is the Skiplagged search behind the native round trip;
// tests swap in a fake.
var nativeSkiplagged = SearchSkiplagged

func searchNativeRoundTrip(ctx context.Context, client *batchexec.Client, origin, destination, date, returnDate string, opts SearchOptions, target string) ([]models.FlightResult, []models.ProviderStatus) {
	if !skiplaggedSearchEligible(client, opts) {
		return nil, nil
	}

	rtOpts := opts
	rtOpts.ReturnDate = returnDate // request the native return fare (legs cleared it)

	result, err := nativeSkiplagged(ctx, origin, destination, date, rtOpts)
	if err != nil {
		return nil, []models.ProviderStatus{{
			ID:     "native_roundtrip:skiplagged",
			Name:   "Skiplagged (native round-trip)",
			Status: models.ClassifyProviderError(err),
			Error:  err.Error(),
			Reason: models.ReasonOf(err),
		}}
	}

	var native []models.FlightResult
	oneWay := 0
	if result != nil {
		for _, f := range result.Flights {
			// Keep only true round-trips. A one-way result here would duplicate
			// the outbound leg already covered by composition.
			if f.FareType == models.FareRoundTrip {
				native = append(native, f)
			} else {
				oneWay++
			}
		}
	}
	native, _ = nativeFares(ctx, native, target)

	status := models.ProviderStatus{
		ID:      "native_roundtrip:skiplagged",
		Name:    "Skiplagged (native round-trip)",
		Status:  okOrNoHit(len(native)),
		Results: len(native),
	}
	if len(native) == 0 {
		status.FixHint = "no native round-trip fare returned; composed pairs used instead"
	}
	if oneWay > 0 { // received, but each duplicates an outbound leg the composition prices
		status.FixHint = strings.TrimPrefix(status.FixHint+fmt.Sprintf("; %d one-way rows left out, the round trip composes its legs instead", oneWay), "; ")
	}
	return native, []models.ProviderStatus{status}
}

// searchGoogleNativeRoundTrip queries Google Flights with a NATIVE round-trip
// request (tripType=1 with the outbound AND return segments in one call) and
// returns genuine round-trip itineraries. Google prices each option at the FULL
// round-trip total — a real return fare, frequently discounted versus two
// one-ways — so these outrank composed split-ticket pairs whenever cheaper.
//
// Google's round-trip flow is two-stage: stage 1 returns the outbound itinerary
// carrying the round-trip total; the specific matched return flight is chosen at
// booking (Google's stage-2 return-leg RPC is undocumented and even mature
// reverse-engineered clients punt on it). So a result that came back with the
// outbound only keeps an empty FareType, its outbound leg and a note that its
// price is the starting round-trip total with the return chosen at booking;
// FareRoundTrip marks only a result that came back with both directions.
//
// Verified live (TestProbeNativeRoundTrip): the native request returns HTTP 200
// with a parseable flight array (74 itineraries on HEL->BCN). Issue #198 was a
// transient rate-limit, not a structural round-trip rejection; routing every
// round-trip to composition-only discarded these real fares.
func searchGoogleNativeRoundTrip(ctx context.Context, client *batchexec.Client, origin, destination, date, returnDate string, opts SearchOptions, target string) ([]models.FlightResult, []models.ProviderStatus) {
	listRes, fromList, listErr := listPageFor(ctx, origin, destination, date, returnDate)
	rtOpts := opts
	rtOpts.ReturnDate = returnDate // request the native round-trip fare in one call
	rtOpts.FirstResult = false     // keep the full list so the cheapest can win
	// A row without fares says when Google can be asked again and links the
	// exact round-trip page (MIK-11488).
	miss := func(st models.ProviderStatus, err error) []models.ProviderStatus {
		noteGoogleMiss(ctx, &st, client, err, origin, destination, date, rtOpts)
		return []models.ProviderStatus{st}
	}
	if !fromList && !googleEligible(ctx) {
		return nil, miss(models.ProviderStatus{
			ID:     "native_roundtrip:google_flights",
			Name:   "Google Flights (native round-trip)",
			Status: models.StatusSkipped,
			Error:  googleSkipNote(ctx, nil),
		}, nil)
	}

	result, err := listRes, listErr
	if !fromList {
		result, err = SearchGooglePage(ctx, client, origin, destination, date, rtOpts)
	}
	if pageNotSent(err) {
		// Not a Google failure: the error says why no page was sent.
		st := models.ProviderStatus{ID: "native_roundtrip:google_flights", Name: "Google Flights (native round-trip)"}
		st.Status, st.Error = models.StatusSkipped, err.Error()
		return nil, miss(st, err)
	}
	if err != nil {
		return nil, miss(models.ProviderStatus{
			ID:     "native_roundtrip:google_flights",
			Name:   "Google Flights (native round-trip)",
			Status: models.ClassifyProviderError(err),
			Error:  err.Error(),
			Reason: models.ReasonOf(err),
		}, err)
	}

	var native []models.FlightResult
	if result != nil {
		native = tagGoogleNativeRoundTrip(result.Flights, origin, destination, date, returnDate, opts.Currency)
		// A list fare's price is for the whole list, so its link is the
		// list page, not a one-pair search that may lack the return behind it.
		if fromList {
			for i := range native {
				native[i].BookingURL = listPageOf(ctx).url
			}
		}
	}
	if target == "" {
		target = RankingCurrency(opts)
	}
	native, converted := nativeFares(ctx, native, target)
	// The results page carries no price, duration, airline, alliance or time
	// filter (MIK-11488), so the native fares get the same local filters the
	// one-way rows get in the merge. The budget is held to the converted fares
	// only; a fare with no rate is not compared with it.
	native = append(filterFlightResults(native[:converted:converted], opts), native[converted:]...)

	status := models.ProviderStatus{
		ID:      "native_roundtrip:google_flights",
		Name:    "Google Flights (native round-trip)",
		Status:  okOrNoHit(len(native)),
		Results: len(native),
	}
	if result != nil {
		status.RetrievedAt = retrievedAtText(result.PageRetrievedAt)
	}
	if len(native) == 0 {
		status.FixHint = "no native round-trip fare returned; composed pairs used instead"
	}
	return native, []models.ProviderStatus{status}
}

// tagGoogleNativeRoundTrip converts raw Google Flights itineraries from a native
// round-trip request into results: each carries the starting round-trip total as
// its price and is FareRoundTrip only when both directions came back (see
// tagNativeRoundTrip); an outbound-only quote keeps its leg tagged "outbound"
// (the matching return flight is selected at booking — Google's stage-2
// return-leg RPC is undocumented), a round-trip booking URL, and a clarifying
// warning. It never
// mutates the source legs (taggedLegs copies) so cached one-way responses stay
// untouched. Pure and deterministic so it can be unit-tested without the network.
func tagGoogleNativeRoundTrip(flights []models.FlightResult, origin, destination, date, returnDate, currency string) []models.FlightResult {
	out := tagNativeRoundTrip(flights, googleNativeRoundTripWarning, buildFlightBookingURL(origin, destination, date, returnDate, currency), destination, date, returnDate)
	// The page parser counts every leg after the first as a stop. On a fare
	// that carries both directions the turnaround is not one: count each
	// direction's own connections (MIK-11488 RT.5).
	for i := range out {
		if out[i].FareType != models.FareRoundTrip {
			continue
		}
		perDirection := map[string]int{}
		for _, l := range out[i].Legs {
			perDirection[l.Direction]++
		}
		stops := 0
		for _, n := range perDirection {
			stops += n - 1
		}
		out[i].Stops = stops
	}
	return out
}

const (
	googleNativeRoundTripWarning = "native Google round-trip fare: the price is the starting round-trip total for this outbound; the return flight and its exact price are chosen at booking"                       // #nosec G101 -- user-facing warning text
	kiwiNativeRoundTripWarning   = "native Kiwi round-trip fare: the price is the starting round-trip total for this outbound; the return flight and its exact price are chosen at booking (open the booking link)" // #nosec G101 -- user-facing warning text
)

// tagNativeRoundTrip converts raw itineraries from a provider's native
// round-trip request into results. Each flight keeps its price (the full
// round-trip total the provider quoted) and gets that round-trip booking URL
// (empty keeps the provider's own deep link).
//
// Leg directions are tagged by date using the real data returned; never
// fabricate a return leg. FareRoundTrip is applied ONLY when a real paired
// inbound leg is present in the response (hasInbound). Outbound-only shells
// ("return selected at booking") deliberately keep empty FareType so users
// are not misled. The warning is added only for the outbound-only case.
// Never mutates source legs. Pure/deterministic for tests.
func tagNativeRoundTrip(flights []models.FlightResult, warning, bookingURL, destination, departDate, returnDate string) []models.FlightResult {
	if len(flights) == 0 {
		return nil
	}
	out := make([]models.FlightResult, 0, len(flights))
	for _, f := range flights {
		legs, hasInbound := directionTaggedLegs(f.Legs, destination, departDate, returnDate)
		f.Legs = legs
		if hasInbound {
			f.FareType = models.FareRoundTrip
		}
		if bookingURL != "" {
			f.BookingURL = bookingURL
		}
		if !hasInbound && warning != "" {
			f.Warnings = append([]string{warning}, f.Warnings...)
		}
		out = append(out, f)
	}
	return out
}

// directionTaggedLegs returns a copy of legs with each leg's Direction set to
// "outbound" or "inbound". The departure dates pick one split point: the first
// leg on or after returnDate that departs from the destination (MIK-11488), or,
// when no leg leaves a place matching the destination, the first leg on or after
// returnDate. That leg and every leg after it are inbound; the rest are
// outbound. A same-day trip splits only at a later leg leaving the
// destination. No split applies when returnDate is empty or before departDate,
// or when no leg qualifies; then every leg is
// "outbound", the safe, non-fabricating default. A split that does not bring the
// trip back to its start is undone (returnsToStart). hasInbound reports whether
// any inbound leg was found.
func directionTaggedLegs(legs []models.FlightLeg, destination, departDate, returnDate string) (tagged []models.FlightLeg, hasInbound bool) {
	out := make([]models.FlightLeg, len(legs))
	copy(out, legs)
	// ISO calendar dates compare correctly as plain strings, so a strict
	// ">" rejects both same-day (==) and inverted (<) date pairs in one check.
	splittable := returnDate != "" && returnDate > departDate
	split := -1 // index of the first return leg
	if splittable {
		split = returnSplit(out, destination, returnDate, true)
		if split < 0 {
			// No leg departs from a place matching the destination (a city
			// code such as LON, say): fall back to the date alone; the
			// return-to-start check below still guards it.
			split = returnSplit(out, destination, returnDate, false)
		}
	} else if returnDate != "" && returnDate == departDate {
		// A day trip: the date cannot split it, but a later leg that leaves
		// the destination can; the return-to-start check still guards it
		// (MIK-11488 RT.6).
		if split = returnSplit(out, destination, returnDate, true); split == 0 {
			split = -1
		}
	}
	for i := range out {
		out[i].Direction = "outbound"
		if split >= 0 && i >= split {
			out[i].Direction = "inbound"
			hasInbound = true
		}
	}
	if hasInbound && !returnsToStart(out) {
		// The date alone said "return", but the trip does not come back to
		// where it started: an overnight outbound connection departing on the
		// return date, say. Keep every leg outbound, the safe default
		// (MIK-11488).
		for i := range out {
			out[i].Direction = "outbound"
		}
		hasInbound = false
	}
	return out, hasInbound
}

// returnSplit is the index of the first leg departing on or after returnDate,
// and, when atDestination is set, departing from the destination; -1 if none.
// ISO calendar dates compare correctly as plain strings.
func returnSplit(legs []models.FlightLeg, destination, returnDate string, atDestination bool) int {
	for i, l := range legs {
		d, ok := legDepartDate(l)
		if ok && d >= returnDate && (!atDestination || samePlace(l.DepartureAirport.Code, destination)) {
			return i
		}
	}
	return -1
}

// returnsToStart reports whether date-tagged legs form a real round trip: the
// first inbound leg departs where the leg before it arrived, and the last leg
// arrives where the first departed. Airports of one city count as one place
// (out to LHR, back from LGW). Missing airport codes fail the check.
func returnsToStart(legs []models.FlightLeg) bool {
	k := -1
	for i, l := range legs {
		if l.Direction == "inbound" {
			k = i
			break
		}
	}
	if k < 1 {
		return false
	}
	start := legs[0].DepartureAirport.Code
	turn := legs[k-1].ArrivalAirport.Code
	return start != "" && turn != "" &&
		samePlace(legs[k].DepartureAirport.Code, turn) &&
		samePlace(legs[len(legs)-1].ArrivalAirport.Code, start)
}

// samePlace reports whether two airport codes are the same airport or two
// airports trvl maps to one city.
func samePlace(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	if a == b {
		return true
	}
	ca, cb := models.ResolveAirportCity(a), models.ResolveAirportCity(b)
	return ca != a && ca == cb
}

// legDepartDate extracts the date prefix of a leg's departure time
// ("2026-07-22T18:40" -> "2026-07-22"), reporting false when the value is too
// short or not date-shaped so the caller falls back to the safe default.
func legDepartDate(leg models.FlightLeg) (string, bool) {
	t := leg.DepartureTime
	if len(t) < 10 || t[4] != '-' || t[7] != '-' {
		return "", false
	}
	return t[:10], true
}

// searchKiwiNativeRoundTrip queries Kiwi for a native round-trip fare (returnDate
// set) and returns its native fares: FareRoundTrip when both legs came back,
// otherwise an outbound-only quote at the starting round-trip total. Verified live
// (TestProbeKiwiRoundTrip / TestProbeKiwiOneWayPrice): Kiwi returns the outbound
// leg priced at the full round-trip total — HEL->BCN one-way is ~102 EUR, the
// round-trip request's cheapest is ~296 EUR — with the matching return chosen at
// booking via the Kiwi deep link. kiwiEligibleOptions wrongly rejects ReturnDate
// as "unsupported" (the same false premise that hid Google's native round-trip),
// so this bypasses that one check while still honouring Kiwi's real option limits
// (airline/alliance/baggage filters) and the production shared-client guard.
func searchKiwiNativeRoundTrip(ctx context.Context, client *batchexec.Client, origin, destination, date, returnDate string, opts SearchOptions, target string) ([]models.FlightResult, []models.ProviderStatus) {
	// Eligibility minus the (incorrect) ReturnDate exclusion: respect Kiwi's
	// genuine filter limits and the shared-client guard, but allow round-trips.
	probe := opts
	probe.ReturnDate = ""
	if !kiwiSearchEligible(client, probe) {
		return nil, nil // unsupported filters / non-shared client — composition covers it
	}

	rtOpts := opts
	rtOpts.ReturnDate = returnDate
	currency := opts.Currency
	if currency == "" {
		currency = "EUR"
	}

	flights, err := SearchKiwiFlights(ctx, origin, destination, date, currency, rtOpts)
	if err != nil {
		return nil, []models.ProviderStatus{{
			ID:     "native_roundtrip:kiwi",
			Name:   "Kiwi (native round-trip)",
			Status: models.ClassifyProviderError(err),
			Error:  err.Error(),
			Reason: models.ReasonOf(err),
		}}
	}

	// Keep Kiwi's own deep link (bookingURL=="") — it already encodes the return.
	native := tagNativeRoundTrip(flights, kiwiNativeRoundTripWarning, "", destination, date, returnDate)
	native, _ = nativeFares(ctx, native, target)

	status := models.ProviderStatus{
		ID:      "native_roundtrip:kiwi",
		Name:    "Kiwi (native round-trip)",
		Status:  okOrNoHit(len(native)),
		Results: len(native),
	}
	if len(native) == 0 {
		status.FixHint = "no native round-trip fare returned; composed pairs used instead"
	}
	return native, []models.ProviderStatus{status}
}

// searchAFKLMNativeRoundTrip attempts to include AFKLM native round-trips in
// the default merge. It reuses afklm.NewProvider (overridable) to detect
// credential presence via ErrNoCredential — no new auth code. On no credential
// it returns immediately with zero results/status (silent). Search errors are
// best-effort (status recorded but search continues). AFKLM always returns
// full both-leg round-trips when ReturnDate is supplied.
func searchAFKLMNativeRoundTrip(ctx context.Context, origin, destination, date, returnDate string, opts SearchOptions) ([]models.FlightResult, []models.ProviderStatus) {
	// test seam: synthetic results (used by unit tests for deterministic AFKLM merge coverage)
	if len(opts.afklmTestFlights) > 0 {
		native := append([]models.FlightResult(nil), opts.afklmTestFlights...)
		target := RankingCurrency(opts)
		native, _ = nativeFares(ctx, native, target)
		return native, []models.ProviderStatus{{
			ID: "native_roundtrip:afklm", Name: "AFKLM (native round-trip)", Status: models.StatusOK, Results: len(native),
		}}
	}

	// Fanout suppression (set by SearchMultiAirport on sub-searches): skip AFKLM
	// so its 1-QPS/100-req-day quota is spent at most once per logical search.
	if opts.suppressAFKLM {
		return nil, nil
	}

	newProvider := opts.afklmNewProvider
	if newProvider == nil {
		// PolicyEnvOnly: this is the DEFAULT merge, which the user did not ask
		// for. It reads AFKLM_KEY and nothing else — no Keychain, no 1Password,
		// no subprocess of any kind. An opportunistic provider must not be able
		// to block a search or surface a credential prompt (#507). Users who
		// keep the key in an external store opt in with `--provider afklm`.
		newProvider = func() (*afklm.AFKLMProvider, error) {
			return afklm.NewProvider(ctx, afklm.PolicyEnvOnly)
		}
	}
	p, err := newProvider()
	if errors.Is(err, afklm.ErrNoCredential) {
		// Silent for the user who never enabled AF-KLM: a status line about a
		// provider they have not heard of is noise on every search.
		//
		// Not silent for the user who did enable it. Someone with AFKLM_OP_REF
		// set has told trvl where their key lives, and the default path
		// deliberately will not read it, so AF-KLM goes missing from results
		// they expect it in. Saying nothing there would look like the provider
		// had broken.
		if hint := afklm.DefaultPathSkipHint(); hint != "" {
			return nil, []models.ProviderStatus{{
				ID:      "native_roundtrip:afklm",
				Name:    "AFKLM (native round-trip)",
				Status:  models.StatusNotConfigured,
				FixHint: hint,
			}}
		}
		return nil, nil // silent, zero latency, zero user signal
	}
	if err != nil {
		// Credentials are present but the provider could not be set up: the
		// user expects AF-KLM fares, so say why they are missing (MIK-8088).
		slog.Debug("afklm: NewProvider error (non-ErrNoCredential); skipping default merge inclusion", "err", logredact.Err(err))
		return nil, []models.ProviderStatus{afklmFailureStatus(err, "setup: "+err.Error())}
	}
	if opts.Party() > 1 {
		return nil, []models.ProviderStatus{partyPriceSkip("native_roundtrip:afklm", "AFKLM (native round-trip)")}
	}

	res, err := p.SearchFlights(ctx, origin, destination, date, models.FlightSearchOptions{
		ReturnDate: returnDate,
		CabinClass: opts.CabinClass,
		MaxStops:   opts.MaxStops,
		SortBy:     opts.SortBy,
		Airlines:   opts.Airlines,
		Adults:     opts.Adults,
		Currency:   opts.Currency,
	})
	if errors.Is(err, afklm.ErrDailyQuota) {
		slog.Debug("afklm: daily quota reached; skipping default merge inclusion")
		st := afklmFailureStatus(nil, "daily request budget exhausted")
		st.Status = models.StatusRateLimited
		// Stated so the raw field is set; "other" is what this text has
		// always read as, and PR 4 changes no emitted reason.
		st.Reason = models.ReasonOther
		st.FixHint = "retry after the daily reset"
		return nil, []models.ProviderStatus{st}
	}
	if err != nil {
		slog.Debug("afklm: search error in default merge (best-effort; does not fail search)", "err", logredact.Err(err))
		return nil, []models.ProviderStatus{afklmFailureStatus(err, err.Error())}
	}
	if res == nil {
		return nil, nil
	}
	if !res.Success {
		msg := res.Error
		if msg == "" {
			msg = "search did not succeed"
		}
		slog.Debug("afklm: soft error from provider", "afklm_error", logredact.Text(msg))
		return nil, []models.ProviderStatus{afklmFailureStatus(errors.New(msg), msg)}
	}

	native := append([]models.FlightResult(nil), res.Flights...)
	target := RankingCurrency(opts)
	native, _ = nativeFares(ctx, native, target)

	st := models.ProviderStatus{
		ID:      "native_roundtrip:afklm",
		Name:    "AFKLM (native round-trip)",
		Status:  okOrNoHit(len(native)),
		Results: len(native),
	}
	return native, []models.ProviderStatus{st}
}

// afklmFailureStatus is the default-merge AFKLM status for a failure; err (when
// non-nil) picks the status class, msg is the user-facing error.
func afklmFailureStatus(err error, msg string) models.ProviderStatus {
	status := models.StatusError
	reason := ""
	if err != nil {
		status = models.ClassifyProviderError(err)
		reason = models.ReasonOf(err)
	}
	return models.ProviderStatus{
		ID:     "native_roundtrip:afklm",
		Name:   "AFKLM (native round-trip)",
		Status: status,
		Error:  msg,
		Reason: reason,
	}
}

// retainCompliantNativeRoundTrip truncates a merged round-trip candidate list
// (already sorted cheapest-first by the caller) to at most max entries, but
// guarantees the cheapest window-compliant native round-trip survives the cut
// even when it would otherwise fall beyond the price cutoff.
//
// This addresses #472: the pre-filter truncation runs BEFORE the departure-time
// window filter. When the cheapest native round-trips violate the window and the
// only compliant native fare is pricier (beyond the cutoff), truncation discards
// it, so the later window filter drops the cheap non-compliant fares and leaves
// only composed multi-stops — the user loses the preferred-carrier product. By
// retaining the cheapest compliant native fare here, that fare is still present
// for the window filter to keep and rank.
//
// Compliance uses the same directional-departure window check as the post-search
// filter (earliest/latest are "HH:MM"; an empty bound means no constraint on that
// side). When the window is unset, no native fare is compliant, nothing is
// truncated, or a compliant native fare already survives, this is a plain
// cheapest-max truncation. The retained fare displaces the most expensive kept
// slot, then the kept slice is re-sorted cheapest-first so the returned list
// stays in the same sorted order the caller (and downstream ranking/truncation)
// expects — a raw swap into the last slot would otherwise leave the displaced
// fare out of price order. The input slice is not mutated.
func retainCompliantNativeRoundTrip(merged []models.FlightResult, earliest, latest string, max int) []models.FlightResult {
	if max <= 0 || len(merged) <= max {
		return merged
	}
	head := merged[:max]
	if earliest == "" && latest == "" {
		return head
	}
	for _, f := range head {
		if isCompliantNativeRoundTrip(f, earliest, latest) {
			return head // a compliant native fare already survives
		}
	}
	for i := max; i < len(merged); i++ {
		if isCompliantNativeRoundTrip(merged[i], earliest, latest) {
			out := make([]models.FlightResult, max)
			copy(out, head)
			out[max-1] = merged[i] // displace the most expensive kept slot
			sort.SliceStable(out, func(a, b int) bool {
				return compareFlightPrices(out[a].PriceForRanking(), out[b].PriceForRanking()) < 0
			})
			return out
		}
	}
	return head
}

// isCompliantNativeRoundTrip reports whether f is a genuine native round-trip
// fare (FareRoundTrip) whose directional departures all fall inside the window.
func isCompliantNativeRoundTrip(f models.FlightResult, earliest, latest string) bool {
	return f.FareType == models.FareRoundTrip && directionalDeparturesInWindow(f, earliest, latest)
}

// flightHasInboundLeg reports whether a result carries a tagged return leg.
func flightHasInboundLeg(f models.FlightResult) bool {
	for _, leg := range f.Legs {
		if leg.Direction == "inbound" {
			return true
		}
	}
	return false
}
