package flights

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"

	"github.com/MikkoParkkola/trvl/internal/batchexec"
	"github.com/MikkoParkkola/trvl/internal/models"
)

const maxPagePassengers = 9

// GooglePageURL is the page for one origin and one destination: a list of one
// on each side, which encodes byte for byte as the single-place page always
// did (MIK-11488 M1, page_list_golden_test.go).
func GooglePageURL(origin, destination, date string, opts SearchOptions) string {
	return GoogleListPageURL([]string{origin}, []string{destination}, date, opts)
}

// GoogleListPageURL addresses Google's public results page for a search
// (MIK-11488). tfs carries the itinerary, passengers, cabin and stop ceiling;
// hl, gl and curr are the only other parameters the page needs.
func GoogleListPageURL(origins, destinations []string, date string, opts SearchOptions) string {
	seg := tfsSegment{
		Origins: origins, Dests: destinations, Date: date, MaxStops: pageStopCeiling(opts.MaxStops),
		Carriers: pageCarriers(opts),
	}
	if opts.ReturnDate == "" {
		seg.LayoverAt, seg.MinWait = upperCodes(opts.LayoverAt), opts.MinLayover
	}
	segments := []tfsSegment{seg}
	if opts.ReturnDate != "" {
		back := seg
		back.Origins, back.Dests, back.Date = destinations, origins, opts.ReturnDate
		segments = append(segments, back)
	}
	travellers := min(max(opts.Adults, 1), maxPagePassengers)
	passengers := make([]int, travellers)
	for i := range passengers {
		passengers[i] = tfsPassengerAdult
	}
	cabin := pageCabin(opts)
	q := url.Values{}
	q.Set("tfs", buildTfs(segments, opts.ReturnDate == "", passengers, cabin))
	q.Set("hl", "en")
	// No currency asked: no gl either, so Google picks the market from the
	// connection, as the RPC route did.
	if gl := CurrencyToGL(opts.Currency); gl != "" {
		q.Set("gl", gl)
	}
	if opts.Currency != "" {
		q.Set("curr", opts.Currency)
	}
	return batchexec.FlightsPageURL + "?" + q.Encode()
}

// pageCarriers is the page's list of airlines. Google reads airlines and
// alliances in one list as "any of these", so with both asked for it gets the
// airlines, the narrower limit, and trvl checks the alliance.
func pageCarriers(opts SearchOptions) []string {
	if len(opts.Airlines) > 0 {
		return upperCodes(opts.Airlines)
	}
	return upperCodes(opts.Alliances)
}

// upperCodes puts codes in one form and order, so equal filters make equal
// requests.
func upperCodes(codes []string) []string {
	var out []string
	for _, c := range codes {
		if c = strings.ToUpper(strings.TrimSpace(c)); c != "" {
			out = append(out, c)
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// unsupportedPageFilters names the requested filters the results page cannot
// carry, so the caller can state them instead of dropping them silently.
func unsupportedPageFilters(opts SearchOptions) []string {
	var missing []string
	if opts.LessEmissions {
		missing = append(missing, "less emissions")
	}
	if opts.CarryOnBags > 0 || opts.CheckedBags > 0 {
		missing = append(missing, "bags")
	}
	if opts.ExcludeBasic {
		missing = append(missing, "exclude basic economy")
	}
	return missing
}

// localPageFilters names the requested filters the page cannot carry that trvl
// applies itself, to the rows the page returned (MIK-11488).
func localPageFilters(opts SearchOptions) []string {
	var local []string
	if opts.MaxPrice > 0 {
		local = append(local, "price")
	}
	if opts.MaxDuration > 0 {
		local = append(local, "duration")
	}
	if len(opts.Airlines) > 0 && len(opts.Alliances) > 0 {
		local = append(local, "alliances")
	}
	// Google would hold both ways to a layover; trvl asks for one on either.
	if opts.ReturnDate != "" && (len(opts.LayoverAt) > 0 || opts.MinLayover > 0) {
		local = append(local, "layovers")
	}
	if opts.DepartAfter != "" || opts.DepartBefore != "" {
		local = append(local, "departure time")
	}
	if opts.Arrive != (TimeWindow{}) {
		local = append(local, "landing time")
	}
	if opts.ReturnDepart != (TimeWindow{}) || opts.ReturnArrive != (TimeWindow{}) {
		local = append(local, "times of the return flight")
	}
	return local
}

// pageRowsComparable reports whether the local filters say something about
// Google's rows as they came: with a price limit, only when every priced row is
// in the ranking currency (the rows are counted before conversion).
func pageRowsComparable(opts SearchOptions, rows []models.FlightResult) bool {
	if opts.MaxPrice <= 0 {
		return true
	}
	cur := RankingCurrency(opts)
	for _, f := range rows {
		if f.Price > 0 && !strings.EqualFold(f.Currency, cur) {
			return false
		}
	}
	return true
}

// pageFilterNote states, on the Google status, what the page could not do:
// filters not applied at all, and filters trvl applied to Google's rows only.
// When the local filters leave none of Google's rows, it gives the count
// before filtering, so the empty answer is not read as "no such flights" (not
// when a price limit met a priced row outside the ranking currency: the rows
// are counted before conversion, so the comparison says nothing).
func pageFilterNote(opts SearchOptions, googleRows []models.FlightResult) (code, hint string) {
	var parts []string
	if missing := unsupportedPageFilters(opts); len(missing) > 0 {
		code = models.FixHintFilterUnsupported
		parts = append(parts, "not applied by Google Flights (its results page cannot carry them): "+strings.Join(missing, ", "))
	}
	if local := localPageFilters(opts); len(local) > 0 {
		if code == "" {
			code = models.FixHintFilterAppliedLocally
		}
		note := "applied by trvl to the rows Google returned, not by Google: " + strings.Join(local, ", ")
		if len(googleRows) > 0 && pageRowsComparable(opts, googleRows) && len(filterFlightResults(googleRows, opts)) == 0 {
			note += fmt.Sprintf("; Google returned %d rows before filtering", len(googleRows))
		}
		parts = append(parts, note)
	}
	return code, strings.Join(parts, "; ")
}

// pageStopCeiling turns trvl's stop filter (0 any, 1 nonstop, 2 one stop, 3
// two or more) into the page's zero-based ceiling; nil means any.
func pageStopCeiling(m models.MaxStops) *int {
	if m <= models.AnyStops {
		return nil
	}
	ceiling := int(m) - 1
	return &ceiling
}

// SearchGooglePage runs a one-way Google Flights search through the public
// results page. The page's rows go through the same row parser the RPC
// answer used. A page that is not a results page fails with its shape named.
func SearchGooglePage(ctx context.Context, client *batchexec.Client, origin, destination, date string, opts SearchOptions) (*models.FlightSearchResult, error) {
	// Nine travellers is Google's ceiling, and the URL builder makes one
	// entry per adult, so a larger count fails here.
	if opts.Adults > maxPagePassengers {
		return failedPageSearch(fmt.Errorf("google flights takes at most %d passengers, got %d", maxPagePassengers, opts.Adults))
	}
	pageURL := GooglePageURL(origin, destination, date, opts)
	key := pageStoreKey("pair", pageURL)
	// Before the pause and the grant: nothing is sent for a stored answer.
	if p, ok := storedFor(ctx, client, key); ok {
		return storedSearch(p, opts), nil
	}
	adm, held := pageAdmission(client, key, func(p batchexec.FlightsPage) (storedPage, bool) {
		res, err := DecodeGooglePage(p, origin, destination, date, opts)
		return storedPage{Flights: res.Flights}, err == nil && len(res.Flights) > 0
	})
	ctx = batchexec.WithPageAdmission(ctx, adm)
	page, err := fetchGooglePage(ctx, client, pageURL, opts.Stealth)
	if errors.Is(err, batchexec.ErrPageHeld) {
		// A search ahead of this one kept the page while this one waited.
		return storedSearch(*held, opts), nil
	}
	if pageNotSent(err) {
		return failedPageSearch(err)
	}
	if err != nil {
		return failedPageSearch(pageError(page, err))
	}
	return DecodeGooglePage(page, origin, destination, date, opts)
}

// storedSearch answers a one-pair search from the store of served pages.
func storedSearch(p storedPage, opts SearchOptions) *models.FlightSearchResult {
	return &models.FlightSearchResult{
		Success: true, TripType: tripTypeForSearch(opts), Count: len(p.Flights),
		Flights: p.Flights, PageRetrievedAt: p.RetrievedAt,
	}
}

// DecodeGooglePage turns one fetched results page into a search result.
//
// "No flights on this route" and "Google changed the page" must never read the
// same (MIK-11488): only a well-formed ds:1 block (an array of at
// least four entries whose two flight buckets, [2] and [3], are each empty or
// a list whose first entry is empty or the row list) with zero rows is an
// empty answer. A block of any other shape is a failure that names a possible
// layout change.
func DecodeGooglePage(page batchexec.FlightsPage, origin, destination, date string, opts SearchOptions) (*models.FlightSearchResult, error) {
	if problem := flightsBlockProblem(page.Data); problem != "" {
		return failedPageSearch(errors.New("google flights results page has an unexpected data shape: " + problem + " (layout changed?)"))
	}
	if err := pageEchoMatches(page.Query, origin, destination, date, opts.ReturnDate); err != nil {
		return failedPageSearch(err)
	}
	rows, err := batchexec.ExtractFlightData(page.Data)
	if err != nil {
		// For a block that passed flightsBlockProblem, the only error
		// ExtractFlightData can return is "no flight data" (batchexec
		// decode.go:179): its other error needs a non-array, which the shape
		// check refused. So this is Google listing no flights: an answer.
		return &models.FlightSearchResult{Success: true, TripType: tripTypeForSearch(opts)}, nil
	}
	parsed := parseFlights(rows)
	if perr := parseFailureIfAllDropped(len(parsed), len(rows)); perr != nil {
		return failedPageSearch(perr)
	}
	if merr := rowsDepartOn(parsed, date); merr != nil {
		return failedPageSearch(merr)
	}
	link := pageLink(origin, destination, date, opts)
	for i := range parsed {
		parsed[i].Provider, parsed[i].BookingURL = "google_flights", link
	}
	result := &models.FlightSearchResult{Success: true, TripType: tripTypeForSearch(opts), Flights: parsed}
	result.Count = len(result.Flights)
	return result, nil
}

// pageLink is the link of a fare from the page. With filters it is the page
// itself: a plain search may not list the fare.
func pageLink(origin, destination, date string, opts SearchOptions) string {
	if len(pageCarriers(opts)) > 0 || len(opts.LayoverAt) > 0 || opts.MinLayover > 0 {
		return GooglePageURL(origin, destination, date, opts)
	}
	return buildFlightBookingURL(origin, destination, date, "", "")
}

func failedPageSearch(err error) (*models.FlightSearchResult, error) {
	return &models.FlightSearchResult{Error: err.Error()}, err
}

// flightsBlockProblem says what is wrong with the shape of a page's flight
// data, or "" when it is well-formed: an array of at least four entries whose
// entries 2 and 3 (the two flight buckets) are each null or a list, a list
// that is not empty starting with null or the row list. The reason names
// JSON types and lengths only, never page content (MIK-11547).
func flightsBlockProblem(data any) string {
	arr, isArray := data.([]any)
	if !isArray {
		return "the flight data is " + jsonKindPhrase(data) + ", want an array"
	}
	if len(arr) < 4 {
		return fmt.Sprintf("the flight data is an array of %d entries, want at least 4", len(arr))
	}
	for i := 2; i <= 3; i++ {
		bucket := arr[i]
		if bucket == nil {
			continue
		}
		list, isList := bucket.([]any)
		if !isList {
			return fmt.Sprintf("entry %d is %s, want a list or null", i, jsonKindPhrase(bucket))
		}
		if len(list) == 0 || list[0] == nil {
			continue
		}
		if _, rowList := list[0].([]any); !rowList {
			return fmt.Sprintf("entry %d starts with %s, want a row list", i, jsonKindPhrase(list[0]))
		}
	}
	return ""
}

// jsonKindPhrase names a decoded JSON value's type with its article.
func jsonKindPhrase(v any) string {
	switch v.(type) {
	case nil:
		return "null"
	case string:
		return "a string"
	case float64:
		return "a number"
	case bool:
		return "a boolean"
	case map[string]any:
		return "an object"
	case []any:
		return "an array"
	}
	return "an unknown value"
}

// pageError names why the page served no results. A bot check, a consent page
// and an in-page error are refusals (reason blocked); they have already armed
// the Flights cooldown.
func pageError(page batchexec.FlightsPage, err error) error {
	if !errors.Is(err, batchexec.ErrFlightsPageRefused) {
		return googleRequestError(err)
	}
	// A rate-limit error object in place of the page: the client has already
	// armed the all-Google pause; say so rather than blame the page layout.
	if batchexec.QuotaRefusal(page.Status, page.Body) {
		return fmt.Errorf("google flights quota refusal (rate-limit error object): %w", models.ErrRateLimited)
	}
	switch page.Shape {
	case batchexec.PageBotCheck:
		return googleBlockedError{msg: "google flights answered with its bot check (Verifying...)"}
	case batchexec.PageConsent:
		return googleBlockedError{msg: "google flights asks for a consent choice"}
	case batchexec.PageErrorResponse:
		return googleBlockedError{msg: "google flights declined the search (error in its results page)"}
	case batchexec.PageFront:
		return googleBlockedError{msg: "google flights sent its front page instead of results; it does this to some networks, cloud servers among them"}
	case batchexec.PageUnsupported:
		return errors.New("google flights does not support this search")
	case batchexec.PageNoData:
		return errors.New("google flights results page carried no flight data (layout changed?)")
	}
	// 429, 403 and 503 keep the typed reasons the RPC route gave them.
	if typed := googleUpstreamStatusError(page.Status); typed != nil {
		return typed
	}
	return fmt.Errorf("google flights results page: unexpected status %d", page.Status)
}
