package mcp

// Usage counts for the MCP server (MIK-10352): every wrapped capability is
// counted once per call, with how it ended, and nothing else. The telemetry
// package keeps the counts; this file decides which outcome a call had.

import (
	"context"
	"sort"

	"github.com/MikkoParkkola/trvl/internal/telemetry"
)

// recordUsage counts one call. A test replaces it to see what is recorded.
var recordUsage = telemetry.RecordUsage

// usageOutcome classifies one call from the handler's own typed result, before
// any post-processing copy: an error, or a typed failure on a flight, hotel or
// ground result, is OutcomeError; one of those searches with no results is
// OutcomeEmpty; anything else is OutcomeOK.
func usageOutcome(structured interface{}, err error) telemetry.Outcome {
	if err != nil {
		return telemetry.OutcomeError
	}
	switch v := structured.(type) {
	case enrichedFlightSearchResult:
		return searchOutcome(v.Success, v.Count, v.Error)
	case *enrichedFlightSearchResult:
		if v != nil {
			return searchOutcome(v.Success, v.Count, v.Error)
		}
	case hotelSearchResponse:
		if v.HotelSearchResult != nil {
			return searchOutcome(v.Success, v.Count, v.Error)
		}
	case *hotelSearchResponse:
		if v != nil && v.HotelSearchResult != nil {
			return searchOutcome(v.Success, v.Count, v.Error)
		}
	case groundSearchResponse:
		if v.GroundSearchResult != nil {
			return searchOutcome(v.Success, v.Count, v.Error)
		}
	case *groundSearchResponse:
		if v != nil && v.GroundSearchResult != nil {
			return searchOutcome(v.Success, v.Count, v.Error)
		}
	}
	return telemetry.OutcomeOK
}

// searchOutcome is the rule for the three search results that can say empty.
func searchOutcome(success bool, count int, errText string) telemetry.Outcome {
	switch {
	case !success || errText != "":
		return telemetry.OutcomeError
	case count == 0:
		return telemetry.OutcomeEmpty
	default:
		return telemetry.OutcomeOK
	}
}

// countOnly wraps a handler that must not get wrapHandler's trip-state code:
// it counts the call and changes nothing else about it.
func (s *Server) countOnly(name string, inner ToolHandler) ToolHandler {
	return func(ctx context.Context, args map[string]any, elicit ElicitFunc, sampling SamplingFunc, progress ProgressFunc) ([]ContentBlock, interface{}, error) {
		// An error until the handler answers, so a panic that the caller
		// recovers still counts.
		outcome := telemetry.OutcomeError
		defer func() { recordUsage(name, outcome) }()
		content, structured, err := inner(ctx, args, elicit, sampling, progress)
		outcome = usageOutcome(structured, err)
		return content, structured, err
	}
}

// startUsageFn is startUsage; a test replaces it to see whether it ran.
var startUsageFn = startUsage

// startUsage starts the daily upload, for a server that stays up for days. It
// does nothing in a build or process where usage is off. The names counted are
// the approved list in internal/telemetry, which
// TestCountedCapabilitiesAreTheSharedApprovedList pins equal to this server's.
func startUsage(ctx context.Context, _ *Server) {
	telemetry.StartUsageTick(ctx)
}

// CountedCapabilities returns the names this server counts: every registered
// handler except the travel router, which only routes to them.
func (s *Server) CountedCapabilities() []string {
	names := make([]string, 0, len(s.handlers))
	for name := range s.handlers {
		if name != "travel" {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	return names
}
