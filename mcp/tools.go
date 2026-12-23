package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"reflect"
	"strings"
	"time"

	"github.com/MikkoParkkola/trvl/internal/telemetry"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
)

// registerTools adds all trvl tool definitions and handlers to the server.
// Handlers are wrapped in closures to give them access to the server for
// recording searches and adding resource_link content blocks.
func registerTools(s *Server) {
	legacyTools := []ToolDef{
		searchFlightsTool(),
		planFlightBundleTool(),
		findInteractiveTool(),
		searchDatesTool(),
		searchAccommodationsTool(),
		searchHotelsTool(),
		searchHotelsWithDetailsTool(),
		searchHotelByNameTool(),
		hotelPricesTool(),
		hotelReviewsTool(),
		destinationInfoTool(),
		tripCostTool(),
		weekendGetawayTool(),
		suggestDatesTool(),
		optimizeMultiCityTool(),
		nearbyPlacesTool(),
		travelGuideTool(),
		localEventsTool(),
		searchGroundTool(),
		searchAirportTransfersTool(),
		planMultimodalTool(),
		searchCarsTool(),
		searchRestaurantsTool(),
		searchDealsTool(),
		planTripTool(),
		searchRouteTool(),
		hotelRoomsTool(),
		watchRoomAvailabilityTool(),
		getPreferencesTool(),
		updatePreferencesTool(),
		detectTravelHacksTool(),
		detectAccommodationHacksTool(),
		searchNaturalTool(),
		listTripsTool(),
		getTripTool(),
		createTripTool(),
		addTripLegTool(),
		markTripBookedTool(),
		exportICSTool(),
		tripWorkspaceTool(),
		getWeatherTool(),
		getBaggageRulesTool(),
		findTripWindowTool(),
		searchLoungesTool(),
		checkVisaTool(),
		calculatePointsValueTool(),
		configureProviderTool(),
		listProvidersTool(),
		removeProviderTool(),
		suggestProvidersTool(),
		testProviderTool(),
		providerHealthTool(),
		optimizeTripDatesTool(),
		assessTripTool(),
		optimizeBookingTool(),
		buildProfileTool(),
		addBookingTool(),
		interviewTripTool(),
		onboardProfileTool(),
		watchPriceTool(),
		listWatchesTool(),
		checkWatchesTool(),
		watchOpportunitiesTool(),
		listOpportunityWatchesTool(),
		searchHiddenCityTool(),
		searchAwardsTool(),
		nestedRTTool(),
		arbitrageReportTool(),
		coalesceTripTool(),
	}
	for i := range legacyTools {
		legacyTools[i] = withRelativeDateNote(legacyTools[i])
	}
	s.toolDefs = make(map[string]ToolDef, len(legacyTools)+1)
	for _, tool := range legacyTools {
		tool = withSearchResultsApp(tool)
		s.toolDefs[tool.Name] = tool
	}
	s.toolDefs["travel"] = travelTool()
	s.tools = advertisedToolSurface(legacyTools)
	s.handlers["travel"] = s.handleTravel
	// plan_journey is a smart capability reachable via the travel router intent,
	// not a legacy compatibility alias — registered as a handler but kept out of
	// the advertised legacyTools surface (see registeredMCPCompatibilityAliasCount).
	s.handlers["plan_journey"] = s.wrapHandler("plan_journey", handleJourney)
	// plan_natural (innovation #7 NL supertool) is a smart capability reachable
	// via the travel router intent and by direct tools/call. Its schema lives in
	// toolDefs for discoverability/validation but it is deliberately kept out of
	// the advertised legacyTools surface so the compatibility-alias count is
	// unchanged.
	s.toolDefs[nlSupertoolName] = nlSupertoolTool()
	s.handlers[nlSupertoolName] = s.wrapHandler(nlSupertoolName, handleNLSupertool)
	// travel_nudges surfaces grounded proactive nudges from the personal travel
	// graph. Like plan_journey, it is a smart capability reachable via the travel
	// router intent and by direct tools/call; its schema lives in toolDefs for
	// discoverability but it is kept out of the advertised legacyTools surface so
	// the compatibility-alias count is unchanged.
	s.toolDefs["travel_nudges"] = travelNudgesTool()
	s.handlers["travel_nudges"] = s.wrapHandler("travel_nudges", handleTravelNudges)
	// lookup_airports (city or code to airports with coordinates) is likewise a
	// smart capability: callable through the router and direct tools/call, not
	// advertised as a legacy alias. It is read-only and offline, so it is
	// registered without wrapHandler: that wrapper's trip-state recording and
	// trip-update notifications read whatever extra arguments a caller sends.
	// It is counted through countOnly, which does nothing else.
	s.toolDefs["lookup_airports"] = lookupAirportsTool()
	s.handlers["lookup_airports"] = s.countOnly("lookup_airports", handleLookupAirports)
	s.handlers["search_flights"] = s.wrapHandler("search_flights", handleSearchFlights)
	s.handlers["plan_flight_bundle"] = s.wrapHandler("plan_flight_bundle", handlePlanFlightBundle)
	s.handlers["find_interactive"] = s.wrapHandler("find_interactive", handleFindInteractive)
	s.handlers["search_dates"] = s.wrapHandler("search_dates", handleSearchDates)
	s.handlers["search_accommodations"] = s.wrapHandler("search_accommodations", handleSearchAccommodations)
	s.handlers["search_hotels"] = s.wrapHandler("search_hotels", handleSearchHotels)
	s.handlers["search_hotels_with_details"] = s.wrapHandler("search_hotels_with_details", handleSearchHotelsWithDetails)
	s.handlers["search_hotel_by_name"] = s.wrapHandler("search_hotel_by_name", handleSearchHotelByName)
	s.handlers["hotel_prices"] = s.wrapHandler("hotel_prices", handleHotelPrices)
	s.handlers["hotel_reviews"] = s.wrapHandler("hotel_reviews", handleHotelReviews)
	s.handlers["destination_info"] = s.wrapHandler("destination_info", handleDestinationInfo)
	s.handlers["calculate_trip_cost"] = s.wrapHandler("calculate_trip_cost", handleTripCost)
	s.handlers["weekend_getaway"] = s.wrapHandler("weekend_getaway", handleWeekendGetaway)
	s.handlers["suggest_dates"] = s.wrapHandler("suggest_dates", handleSuggestDates)
	s.handlers["optimize_multi_city"] = s.wrapHandler("optimize_multi_city", handleOptimizeMultiCity)
	s.handlers["nearby_places"] = s.wrapHandler("nearby_places", handleNearbyPlaces)
	s.handlers["travel_guide"] = s.wrapHandler("travel_guide", handleTravelGuide)
	s.handlers["local_events"] = s.wrapHandler("local_events", handleLocalEvents)
	s.handlers["search_ground"] = s.wrapHandler("search_ground", handleSearchGround)
	s.handlers["search_airport_transfers"] = s.wrapHandler("search_airport_transfers", handleSearchAirportTransfers)
	s.handlers["plan_multimodal"] = s.wrapHandler("plan_multimodal", handlePlanMultimodal)
	s.handlers["search_cars"] = s.wrapHandler("search_cars", handleSearchCars)
	s.handlers["search_restaurants"] = s.wrapHandler("search_restaurants", handleSearchRestaurants)
	s.handlers["search_deals"] = s.wrapHandler("search_deals", handleSearchDeals)
	s.handlers["plan_trip"] = s.wrapHandler("plan_trip", handlePlanTrip)
	s.handlers["search_route"] = s.wrapHandler("search_route", handleSearchRoute)
	s.handlers["hotel_rooms"] = s.wrapHandler("hotel_rooms", handleHotelRooms)
	s.handlers["watch_room_availability"] = s.wrapHandler("watch_room_availability", handleWatchRoomAvailability)
	s.handlers["get_preferences"] = s.wrapHandler("get_preferences", handleGetPreferences)
	s.handlers["update_preferences"] = s.wrapHandler("update_preferences", handleUpdatePreferences)
	s.handlers["detect_travel_hacks"] = s.wrapHandler("detect_travel_hacks", handleDetectTravelHacks)
	s.handlers["detect_accommodation_hacks"] = s.wrapHandler("detect_accommodation_hacks", handleDetectAccommodationHacks)
	s.handlers["search_natural"] = s.wrapHandler("search_natural", handleSearchNatural)
	s.handlers["list_trips"] = s.wrapHandler("list_trips", handleListTrips)
	s.handlers["get_trip"] = s.wrapHandler("get_trip", handleGetTrip)
	s.handlers["create_trip"] = s.wrapHandler("create_trip", handleCreateTrip)
	s.handlers["add_trip_leg"] = s.wrapHandler("add_trip_leg", handleAddTripLeg)
	s.handlers["mark_trip_booked"] = s.wrapHandler("mark_trip_booked", handleMarkTripBooked)
	s.handlers["export_ics"] = s.wrapHandler("export_ics", handleExportICS)
	s.handlers["trip_workspace"] = s.wrapHandler("trip_workspace", handleTripWorkspace)
	s.handlers["get_weather"] = s.wrapHandler("get_weather", handleGetWeather)
	s.handlers["get_baggage_rules"] = s.wrapHandler("get_baggage_rules", handleGetBaggageRules)
	s.handlers["find_trip_window"] = s.wrapHandler("find_trip_window", handleFindTripWindow)
	s.handlers["search_lounges"] = s.wrapHandler("search_lounges", handleSearchLounges)
	s.handlers["check_visa"] = s.wrapHandler("check_visa", handleCheckVisa)
	s.handlers["calculate_points_value"] = s.wrapHandler("calculate_points_value", handleCalculatePointsValue)
	s.handlers["configure_provider"] = s.wrapHandler("configure_provider", s.wrapProviderHandler(handleConfigureProvider))
	s.handlers["list_providers"] = s.wrapHandler("list_providers", s.wrapProviderHandler(handleListProviders))
	s.handlers["remove_provider"] = s.wrapHandler("remove_provider", s.wrapProviderHandler(handleRemoveProvider))
	s.handlers["suggest_providers"] = s.wrapHandler("suggest_providers", s.wrapProviderHandler(handleSuggestProviders))
	s.handlers["test_provider"] = s.wrapHandler("test_provider", s.wrapProviderHandler(handleTestProvider))
	s.handlers["provider_health"] = s.wrapHandler("provider_health", s.wrapProviderHandler(handleProviderHealth))
	s.handlers["optimize_trip_dates"] = s.wrapHandler("optimize_trip_dates", handleOptimizeTripDates)
	s.handlers["assess_trip"] = s.wrapHandler("assess_trip", handleAssessTrip)
	s.handlers["optimize_booking"] = s.wrapHandler("optimize_booking", handleOptimizeBooking)
	s.handlers["build_profile"] = s.wrapHandler("build_profile", handleBuildProfile)
	s.handlers["add_booking"] = s.wrapHandler("add_booking", handleAddBooking)
	s.handlers["interview_trip"] = s.wrapHandler("interview_trip", handleInterviewTrip)
	s.handlers["onboard_profile"] = s.wrapHandler("onboard_profile", handleOnboardProfile)
	s.handlers["watch_price"] = s.wrapHandler("watch_price", handleWatchPrice)
	s.handlers["list_watches"] = s.wrapHandler("list_watches", handleListWatches)
	s.handlers["check_watches"] = s.wrapHandler("check_watches", handleCheckWatches)
	s.handlers["watch_opportunities"] = s.wrapHandler("watch_opportunities", handleWatchOpportunities)
	s.handlers["list_opportunity_watches"] = s.wrapHandler("list_opportunity_watches", handleListOpportunityWatches)
	s.handlers["search_hidden_city"] = s.wrapHandler("search_hidden_city", handleSearchHiddenCity)
	s.handlers["search_awards"] = s.wrapHandler("search_awards", handleSearchAwards)
	s.handlers["optimize_nested_rt"] = s.wrapHandler("optimize_nested_rt", handleOptimizeNestedRT)
	s.handlers["arbitrage_report"] = s.wrapHandler("arbitrage_report", handleArbitrageReport)
	s.handlers["coalesce_trip"] = s.wrapHandler("coalesce_trip", handleCoalesceTrip)
}

// wrapHandler returns a ToolHandler that delegates to the inner handler and
// then post-processes the result to add resource_link blocks and record the
// search in trip state. name is used for slog metrics.
func (s *Server) wrapHandler(name string, inner ToolHandler) ToolHandler {
	return func(ctx context.Context, args map[string]any, elicit ElicitFunc, sampling SamplingFunc, progress ProgressFunc) ([]ContentBlock, interface{}, error) {
		// Count the call once, whichever way it ends. The outcome is the
		// handler's own, taken the moment it returns or its panic is recovered,
		// so a failure in the post-processing below cannot change it; until the
		// handler has answered (a queue wait that times out) it stays an error.
		outcome := telemetry.OutcomeError
		defer func() { recordUsage(name, outcome) }()

		// Start span before semaphore so queued time is part of the span.
		ctx, span := telemetry.Tracer().Start(ctx, "mcp.tool."+name)
		defer span.End()
		span.SetAttributes(attribute.String("tool.name", name))

		enqueueTime := time.Now()

		// Enforce a per-tool timeout to prevent hung queries. MCP clients
		// (especially AI agents) may spawn many parallel tool calls without
		// timeouts, causing searches to hang indefinitely on slow/blocked
		// upstream APIs.
		if _, hasDeadline := ctx.Deadline(); !hasDeadline {
			var cancel context.CancelFunc
			ctx, cancel = context.WithTimeout(ctx, effectiveToolTimeout())
			defer cancel()
		}

		// Limit concurrent search tool executions. AI agents can fire 8+
		// parallel searches simultaneously, overwhelming upstream rate limits
		// and consuming all available connections. The semaphore ensures at
		// most maxConcurrentTools searches run at once; excess requests wait
		// (with timeout) rather than all hitting the network simultaneously.
		select {
		case s.toolSem <- struct{}{}:
			defer func() { <-s.toolSem }()
		case <-ctx.Done():
			return nil, nil, fmt.Errorf("tool execution queued but timed out waiting for a slot: %w", ctx.Err())
		}

		queuedMs := time.Since(enqueueTime).Milliseconds()
		span.SetAttributes(attribute.Int64("tool.queued_ms", queuedMs))
		inflight := len(s.toolSem)
		slog.Info("mcp_tool_start", "tool", name, "queued_ms", queuedMs, "inflight_count", inflight)
		startTime := time.Now()

		// Recover from panics in tool handlers. A nil-pointer dereference or
		// index-out-of-bounds in a parse function must not crash the MCP
		// server — convert to a tool-call error so the agent can retry.
		var content []ContentBlock
		var structured interface{}
		var err error
		func() {
			defer func() {
				if r := recover(); r != nil {
					err = fmt.Errorf("tool panicked: %v", r)
					slog.Error("tool handler panic recovered", "panic", r)
				}
			}()
			content, structured, err = inner(ctx, args, elicit, sampling, progress)
		}()
		outcome = usageOutcome(structured, err)

		elapsedMs := time.Since(startTime).Milliseconds()
		span.SetAttributes(attribute.Int64("tool.elapsed_ms", elapsedMs))
		// inflight_count at done is before semaphore release (defer fires on return).
		slog.Info("mcp_tool_done", "tool", name, "elapsed_ms", elapsedMs, "inflight_count", len(s.toolSem)-1)

		if err != nil {
			span.RecordError(err)
			span.SetStatus(codes.Error, err.Error())
			return content, structured, err
		}

		// Post-process: add resource links and record searches based on args.
		content = s.addResourceLinks(content, args)
		s.recordSearchFromArgsFor(ownerFrom(ctx), args, structured)

		// Notify subscribers when trip-mutating tools complete.
		s.notifyTripUpdate(args)

		clonedContent := cloneContentBlocks(content)

		clonedStructured, cloneErr := cloneStructuredContent(structured)
		if cloneErr != nil {
			return nil, nil, fmt.Errorf("clone structured content: %w", cloneErr)
		}

		return clonedContent, clonedStructured, nil
	}
}

func toolExecutionError(label string, err error) error {
	return fmt.Errorf("%s failed: %w", label, err)
}

func toolResultError(label, message string) error {
	return fmt.Errorf("%s failed: %s", label, message)
}

// notifyTripUpdate fires resource-updated notifications for trip mutations.
// Called for any tool that writes to the trip store; checks args for trip_id.
func (s *Server) notifyTripUpdate(args map[string]any) {
	tripID := argString(args, "trip_id")
	if tripID == "" {
		// create_trip returns the ID in the result, not args; check for "name"
		// as a proxy (only create_trip has name but no trip_id).
		// We still notify the list resource so clients re-fetch.
		if argString(args, "name") != "" && argString(args, "check_in") == "" {
			s.SendResourceUpdated("trvl://trips")
		}
		return
	}
	// Notify both the specific trip resource and the list.
	s.SendResourceUpdated(fmt.Sprintf("trvl://trips/%s", tripID))
	s.SendResourceUpdated("trvl://trips")
}

// --- Suggestion types ---

// Suggestion represents a follow-up action the user might take.
type Suggestion struct {
	Action      string         `json:"action"`
	Description string         `json:"description"`
	Params      map[string]any `json:"params,omitempty"`
}

// --- Helper: extract values from args ---

func argString(args map[string]any, key string) string {
	if args == nil {
		return ""
	}
	v, ok := args[key]
	if !ok {
		return ""
	}
	s, ok := v.(string)
	if !ok {
		return ""
	}
	return s
}

func argInt(args map[string]any, key string, def int) int {
	if args == nil {
		return def
	}
	v, ok := args[key]
	if !ok {
		return def
	}
	switch n := v.(type) {
	case float64:
		return int(n)
	case int:
		return n
	case json.Number:
		i, err := n.Int64()
		if err != nil {
			return def
		}
		return int(i)
	default:
		return def
	}
}

func argFloat(args map[string]any, key string, def float64) float64 {
	if args == nil {
		return def
	}
	v, ok := args[key]
	if !ok {
		return def
	}
	switch n := v.(type) {
	case float64:
		return n
	case int:
		return float64(n)
	case json.Number:
		f, err := n.Float64()
		if err != nil {
			return def
		}
		return f
	default:
		return def
	}
}

func argStringSlice(args map[string]any, key string) []string {
	if args == nil {
		return nil
	}
	v, ok := args[key]
	if !ok {
		return nil
	}
	// Try string (comma-separated).
	if s, ok := v.(string); ok && s != "" {
		parts := strings.Split(s, ",")
		var result []string
		for _, p := range parts {
			p = strings.TrimSpace(p)
			if p != "" {
				result = append(result, p)
			}
		}
		return result
	}
	// Try []any (JSON array).
	if arr, ok := v.([]any); ok {
		var result []string
		for _, elem := range arr {
			if s, ok := elem.(string); ok {
				result = append(result, s)
			}
		}
		return result
	}
	return nil
}

func argIntSlice(args map[string]any, key string) []int {
	if args == nil {
		return nil
	}
	v, ok := args[key]
	if !ok {
		return nil
	}
	switch values := v.(type) {
	case []int:
		return append([]int(nil), values...)
	case []any:
		result := make([]int, 0, len(values))
		for _, elem := range values {
			switch n := elem.(type) {
			case float64:
				result = append(result, int(n))
			case int:
				result = append(result, n)
			case json.Number:
				i, err := n.Int64()
				if err == nil {
					result = append(result, int(i))
				}
			}
		}
		return result
	case string:
		if strings.TrimSpace(values) == "" {
			return nil
		}
		parts := strings.Split(values, ",")
		result := make([]int, 0, len(parts))
		for _, part := range parts {
			part = strings.TrimSpace(part)
			if part == "" {
				continue
			}
			n := json.Number(part)
			i, err := n.Int64()
			if err == nil {
				result = append(result, int(i))
			}
		}
		return result
	default:
		return nil
	}
}

func argBool(args map[string]any, key string, def bool) bool {
	if args == nil {
		return def
	}
	v, ok := args[key]
	if !ok {
		return def
	}
	b, ok := v.(bool)
	if !ok {
		return def
	}
	return b
}

// --- Resource link and search recording ---

// addResourceLinks inspects the tool arguments and appends a resource_link
// content block so the user can re-fetch updated prices later.
func (s *Server) addResourceLinks(content []ContentBlock, args map[string]any) []ContentBlock {
	origin := strings.ToUpper(argString(args, "origin"))
	dest := strings.ToUpper(argString(args, "destination"))
	date := argString(args, "departure_date")

	// Flight search: resource link for price watch. The link checks the
	// one-way outbound fare, so a round trip's link says so.
	if origin != "" && dest != "" && date != "" {
		desc := watchLinkDescription
		if argString(args, "return_date") != "" {
			desc = watchLinkDescriptionRoundTrip
		}
		content = append(content, ContentBlock{
			Type:        "resource_link",
			URI:         fmt.Sprintf("trvl://watch/%s-%s-%s", origin, dest, date),
			Name:        fmt.Sprintf("%s->%s flight prices", origin, dest),
			Description: desc,
		})
	}

	// Hotel search: resource link referencing the location.
	location := argString(args, "location")
	checkIn := argString(args, "check_in")
	checkOut := argString(args, "check_out")
	if location != "" && checkIn != "" && checkOut != "" {
		// Sanitize location for URI (replace spaces with underscores).
		safeLocation := strings.ReplaceAll(strings.TrimSpace(location), " ", "_")
		content = append(content, ContentBlock{
			Type:        "resource_link",
			URI:         fmt.Sprintf("trvl://search/hotels/%s-%s-%s", safeLocation, checkIn, checkOut),
			Name:        fmt.Sprintf("%s hotel prices", location),
			Description: "Re-fetch to check for price changes",
		})
	}

	return content
}

// recordSearchFromArgs inspects the structured result and args to record the
// search in the trip state for the session summary resource.
func (s *Server) recordSearchFromArgs(args map[string]any, structured interface{}) {
	s.recordSearchFromArgsFor("", args, structured)
}

// recordSearchFromArgsFor is recordSearchFromArgs for one watch owner.
func (s *Server) recordSearchFromArgsFor(owner string, args map[string]any, structured interface{}) {
	if structured == nil || args == nil {
		return
	}

	// Try to extract common fields via JSON round-trip.
	data, err := json.Marshal(structured)
	if err != nil {
		return
	}
	var m map[string]interface{}
	if err := json.Unmarshal(data, &m); err != nil {
		return
	}

	// Determine search type and extract best price.
	origin := strings.ToUpper(argString(args, "origin"))
	dest := strings.ToUpper(argString(args, "destination"))
	date := argString(args, "departure_date")
	location := argString(args, "location")

	switch {
	case origin != "" && dest != "" && date != "":
		// Flight search.
		bestPrice, currency := extractBestFlightPrice(m)
		retDate := argString(args, "return_date")
		query := fmt.Sprintf("%s->%s %s", origin, dest, date)
		if retDate != "" {
			query += fmt.Sprintf(" (round-trip return %s)", retDate)
		}
		s.recordSearchFor(owner, "flight", query, bestPrice, currency)

		// Cache the price for watch resources: a watch link checks the
		// one-way fare with no filters, so only a one-way search its reader
		// repeats seeds it.
		if bestPrice > 0 && retDate == "" && watchRepeats(args) {
			s.priceCache.set(watchCacheKey(owner, origin, dest, date, currency), bestPrice)
		}

	case location != "":
		// Hotel or destination search.
		checkIn := argString(args, "check_in")
		checkOut := argString(args, "check_out")
		if checkIn != "" && checkOut != "" {
			// Hotel search.
			bestPrice, currency := extractBestHotelPrice(m)
			query := fmt.Sprintf("%s %s to %s", location, checkIn, checkOut)
			s.recordSearchFor(owner, "hotel", query, bestPrice, currency)
		} else {
			// Destination info.
			query := location
			s.recordSearchFor(owner, "destination", query, 0, "")
		}
	}
}

// Descriptions of a legacy flight watch link: it re-checks the one-way fare.
const (
	watchLinkDescription          = "Re-fetch to check for price changes"
	watchLinkDescriptionRoundTrip = "Re-fetch to check the one-way outbound fare on this date; it does not price the round trip"
)

// watchNeutralArgs are the search arguments a legacy watch check repeats or
// that do not change which fares are found.
var watchNeutralArgs = map[string]bool{
	"origin": true, "destination": true, "departure_date": true, "return_date": true,
	"sort_by": true, "currency": true, "provider_timeout": true, "seat_preference": true,
}

// watchTravellerArgs are traveller counts; one traveller is what the watch
// check prices, so a count of 1 (the tools' default) is no filter.
var watchTravellerArgs = map[string]bool{"adults": true, "passengers": true, "travelers": true}

// watchRepeats reports whether a legacy watch check, which searches with no
// filters, repeats the search args describe: every other argument is unset,
// zero, or the default (economy cabin, any stops).
func watchRepeats(args map[string]any) bool {
	for k, v := range args {
		if watchNeutralArgs[k] {
			continue
		}
		switch x := v.(type) {
		case nil:
		case string:
			if s := strings.ToLower(strings.TrimSpace(x)); s != "" && s != "economy" && s != "any" {
				return false
			}
		case float64:
			if x != 0 && !(x == 1 && watchTravellerArgs[k]) {
				return false
			}
		case bool:
			if x {
				return false
			}
		case []any:
			if len(x) != 0 {
				return false
			}
		default:
			return false
		}
	}
	return true
}

// extractBestFlightPrice extracts the cheapest flight price from a structured
// result, with that row's currency; a row with no currency is no price.
func extractBestFlightPrice(m map[string]interface{}) (float64, string) {
	flightsRaw, ok := m["flights"]
	if !ok {
		return 0, ""
	}
	flightsList, ok := flightsRaw.([]interface{})
	if !ok || len(flightsList) == 0 {
		return 0, ""
	}
	var best float64
	var currency string
	for _, f := range flightsList {
		fm, ok := f.(map[string]interface{})
		if !ok {
			continue
		}
		price, _ := fm["price"].(float64)
		c, _ := fm["currency"].(string)
		if price > 0 && c != "" && (best == 0 || price < best) {
			best, currency = price, c
		}
	}
	return best, currency
}

// extractBestHotelPrice extracts the cheapest hotel price from a structured result.
func extractBestHotelPrice(m map[string]interface{}) (float64, string) {
	hotelsRaw, ok := m["hotels"]
	if !ok {
		return 0, ""
	}
	hotelsList, ok := hotelsRaw.([]interface{})
	if !ok || len(hotelsList) == 0 {
		return 0, ""
	}
	var best float64
	var currency string
	for _, h := range hotelsList {
		hm, ok := h.(map[string]interface{})
		if !ok {
			continue
		}
		price, _ := hm["price"].(float64)
		if price > 0 && (best == 0 || price < best) {
			best = price
			if c, ok := hm["currency"].(string); ok {
				currency = c
			}
		}
	}
	return best, currency
}

// --- Content block builder ---

// buildAnnotatedContentBlocks creates a text summary block (for user) and a
// structured JSON block (for assistant), with content annotations per the
// 2025-11-25 spec. The JSON block repeats structuredContent, so it is compact:
// indented, it was ~121 KB of a ~197 KB 53-route search_ground response.
func buildAnnotatedContentBlocks(summary string, data any) ([]ContentBlock, error) {
	jsonData, err := json.Marshal(data)
	if err != nil {
		return nil, fmt.Errorf("marshal result: %w", err)
	}

	return []ContentBlock{
		{
			Type: "text",
			Text: summary,
			Annotations: &ContentAnnotation{
				Audience: []string{"user"},
				Priority: 1.0,
			},
		},
		{
			Type: "text",
			Text: string(jsonData),
			Annotations: &ContentAnnotation{
				Audience: []string{"assistant"},
				Priority: 0.5,
			},
		},
	}, nil
}

func cloneContentBlocks(blocks []ContentBlock) []ContentBlock {
	if len(blocks) == 0 {
		return nil
	}

	cloned := make([]ContentBlock, len(blocks))
	copy(cloned, blocks)
	for i := range cloned {
		if cloned[i].Annotations != nil {
			annotation := *cloned[i].Annotations
			annotation.Audience = append([]string(nil), annotation.Audience...)
			cloned[i].Annotations = &annotation
		}
	}

	return cloned
}

func cloneStructuredContent(data any) (any, error) {
	if data == nil {
		return nil, nil
	}

	value := reflect.ValueOf(data)
	if !value.IsValid() {
		return nil, nil
	}

	switch value.Kind() {
	case reflect.Pointer:
		if value.IsNil() {
			return data, nil
		}
		return cloneStructuredIntoNewValue(data, value.Type().Elem(), true)
	case reflect.Struct:
		return cloneStructuredIntoNewValue(data, value.Type(), false)
	case reflect.Slice, reflect.Map:
		if value.IsNil() {
			return data, nil
		}
		return cloneStructuredIntoNewValue(data, value.Type(), false)
	default:
		return data, nil
	}
}

func cloneStructuredIntoNewValue(data any, targetType reflect.Type, returnPointer bool) (any, error) {
	payload, err := json.Marshal(data)
	if err != nil {
		return nil, fmt.Errorf("marshal structured content: %w", err)
	}

	target := reflect.New(targetType)
	if err := json.Unmarshal(payload, target.Interface()); err != nil {
		return nil, fmt.Errorf("unmarshal structured content: %w", err)
	}

	if returnPointer {
		return target.Interface(), nil
	}
	return target.Elem().Interface(), nil
}
