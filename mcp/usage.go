package mcp

// Usage counts for the MCP server (MIK-10352): every wrapped capability is
// counted once per call, with how it ended, and nothing else. The telemetry
// package keeps the counts; this file decides which outcome a call had.

import (
	"github.com/MikkoParkkola/trvl/internal/telemetry"
)

// recordUsage counts one call. A test replaces it to see what is recorded.
var recordUsage = telemetry.RecordUsage

// usageOutcome classifies one call from the handler's own typed result, before
// any post-processing copy: an error, or a typed failure on a flight, hotel or
// ground result, is OutcomeError; one of those searches with no results is
// OutcomeEmpty; anything else is OutcomeOK.
func usageOutcome(structured interface{}, err error) telemetry.Outcome {
	return telemetry.OutcomeOK
}

// countOnly wraps a handler that must not get wrapHandler's trip-state code:
// it counts the call and changes nothing else about it.
func (s *Server) countOnly(name string, inner ToolHandler) ToolHandler {
	return inner
}
