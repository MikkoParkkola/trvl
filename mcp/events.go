package mcp

import (
	"encoding/json"
	"errors"
	"time"

	"github.com/MikkoParkkola/trvl/internal/watch"
)

// Price drops as MCP events (io.modelcontextprotocol/events, Beta, SEP-3415),
// poll delivery only. An event exists after a watch checker has recorded a
// lower price in the user's watch store; serving it runs no search and needs no
// public URL. The store holds one user's watches: events show every watch to a
// caller with read scope, the same boundary list_watches has.

const (
	eventsExtensionID  = "io.modelcontextprotocol/events"
	priceDropEventName = "price_drop"

	metaClientCapabilities = "io.modelcontextprotocol/clientCapabilities"

	// eventsPollIdleMs follows the watch checker's 30-minute cadence: a price can
	// not change faster than it is recorded.
	eventsPollIdleMs = 30 * 60 * 1000
	// eventsPollBacklogMs is how soon to ask again when the page was full.
	eventsPollBacklogMs = 1000
)

// eventsPageLimit is how many occurrences one poll returns at most.
var eventsPageLimit = 100

// clientOptedIntoEvents reports whether the request's client capabilities
// declare the events extension.
func clientOptedIntoEvents(req *Request) bool {
	if req == nil || len(req.Params) == 0 {
		return false
	}
	var params struct {
		Meta map[string]any `json:"_meta"`
	}
	if err := json.Unmarshal(req.Params, &params); err != nil || params.Meta == nil {
		return false
	}
	caps, _ := params.Meta[metaClientCapabilities].(map[string]any)
	ext, _ := caps["extensions"].(map[string]any)
	_, ok := ext[eventsExtensionID]
	return ok
}

// eventsRefused is the answer to an events/* request the server does not
// serve: not a 2026-07-28 request, or the client did not opt in.
func eventsRefused(req *Request) *Response {
	version, err := protocolOf(req)
	if err == nil && isProtocol2026(version) && clientOptedIntoEvents(req) {
		return nil
	}
	return &Response{JSONRPC: "2.0", ID: req.ID, Error: &Error{Code: -32601, Message: "method not found: " + req.Method}}
}

func priceDropEventType() map[string]any {
	return map[string]any{
		"name":        priceDropEventName,
		"description": "A watched price fell: a recorded observation priced lower than the previous one for the same watch. Raised only when a watch checker has recorded it; no search runs when you poll.",
		"inputSchema": map[string]any{
			"type": "object",
			"properties": map[string]any{
				"watch_id": map[string]any{"type": "string", "description": "Only this watch. Omit for every watch."},
			},
		},
		"payloadSchema": map[string]any{
			"type": "object",
			"properties": map[string]any{
				"watch_id":       map[string]any{"type": "string"},
				"type":           map[string]any{"type": "string"},
				"origin":         map[string]any{"type": "string"},
				"destination":    map[string]any{"type": "string"},
				"previous_price": map[string]any{"type": "number"},
				"price":          map[string]any{"type": "number"},
				"currency":       map[string]any{"type": "string"},
				"below_goal":     map[string]any{"type": "boolean"},
				"observed_at":    map[string]any{"type": "string", "format": "date-time"},
			},
		},
		"delivery": []string{"poll"},
	}
}

func (s *Server) handleEventsList(req *Request) *Response {
	if refused := eventsRefused(req); refused != nil {
		return refused
	}
	return &Response{JSONRPC: "2.0", ID: req.ID, Result: map[string]any{"events": []any{priceDropEventType()}}}
}

func invalidParams(req *Request, msg string) *Response {
	return &Response{JSONRPC: "2.0", ID: req.ID, Error: &Error{Code: -32602, Message: msg}}
}

func (s *Server) handleEventsPoll(req *Request) *Response {
	if refused := eventsRefused(req); refused != nil {
		return refused
	}
	var params struct {
		Name      string         `json:"name"`
		Arguments map[string]any `json:"arguments"`
		Cursor    *string        `json:"cursor"`
		MaxAgeMs  int64          `json:"maxAgeMs"`
	}
	if err := json.Unmarshal(req.Params, &params); err != nil {
		return invalidParams(req, "invalid events/poll parameters")
	}
	if params.Name != priceDropEventName {
		return invalidParams(req, "unknown event name")
	}
	watchID, _ := params.Arguments["watch_id"].(string)
	cursor := ""
	if params.Cursor != nil {
		cursor = *params.Cursor
	}

	store, err := watch.DefaultStore()
	if err != nil {
		return &Response{JSONRPC: "2.0", ID: req.ID, Error: &Error{Code: -32603, Message: "watch store unavailable"}}
	}
	page, err := store.PollPriceDrops(watchID, cursor, watch.PollOptions{
		Limit:  eventsPageLimit,
		MaxAge: time.Duration(params.MaxAgeMs) * time.Millisecond,
	})
	switch {
	case errors.Is(err, watch.ErrBadCursor):
		return invalidParams(req, "invalid cursor")
	case errors.Is(err, watch.ErrUnknownWatch):
		return invalidParams(req, "unknown watch")
	case err != nil:
		return &Response{JSONRPC: "2.0", ID: req.ID, Error: &Error{Code: -32603, Message: "watch store unavailable"}}
	}

	occurrences := make([]any, 0, len(page.Drops))
	for _, d := range page.Drops {
		occurrences = append(occurrences, map[string]any{
			"eventId":   d.EventID,
			"name":      priceDropEventName,
			"timestamp": d.ObservedAt.UTC().Format(time.RFC3339Nano),
			"cursor":    d.Cursor,
			"data": map[string]any{
				"watch_id":       d.WatchID,
				"type":           d.Type,
				"origin":         d.Origin,
				"destination":    d.Destination,
				"previous_price": d.PreviousPrice,
				"price":          d.Price,
				"currency":       d.Currency,
				"below_goal":     d.BelowGoal,
				"observed_at":    d.ObservedAt.UTC().Format(time.RFC3339Nano),
			},
		})
	}
	next := eventsPollIdleMs
	if page.More {
		next = eventsPollBacklogMs
	}
	result := map[string]any{"events": occurrences, "cursor": page.Cursor, "nextPollMs": next}
	if page.Truncated {
		result["truncated"] = true
	}
	return &Response{JSONRPC: "2.0", ID: req.ID, Result: result}
}
