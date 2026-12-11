package mcp

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/MikkoParkkola/trvl/internal/models"
	"github.com/MikkoParkkola/trvl/internal/telemetry"
)

// usageCall is one call the recorder was told about.
type usageCall struct {
	name    string
	outcome telemetry.Outcome
}

// captureUsage replaces the recorder for one test and returns what it saw.
func captureUsage(t *testing.T) *[]usageCall {
	t.Helper()
	var calls []usageCall
	old := recordUsage
	recordUsage = func(name string, outcome telemetry.Outcome) {
		calls = append(calls, usageCall{name, outcome})
	}
	t.Cleanup(func() { recordUsage = old })
	return &calls
}

func TestUsageOutcomeClassifiesFromTheTypedResult(t *testing.T) {
	boom := errors.New("boom")
	cases := []struct {
		name       string
		structured interface{}
		err        error
		want       telemetry.Outcome
	}{
		{"error wins over a good result", enrichedFlightSearchResult{Success: true, Count: 3}, boom, telemetry.OutcomeError},
		{"flights with results", enrichedFlightSearchResult{Success: true, Count: 3}, nil, telemetry.OutcomeOK},
		{"flights none", enrichedFlightSearchResult{Success: true}, nil, telemetry.OutcomeEmpty},
		{"flights failed", enrichedFlightSearchResult{Success: false}, nil, telemetry.OutcomeError},
		{"flights with an error text", enrichedFlightSearchResult{Success: true, Count: 1, Error: "partial"}, nil, telemetry.OutcomeError},
		{"flights pointer none", &enrichedFlightSearchResult{Success: true}, nil, telemetry.OutcomeEmpty},
		{"hotels with results", hotelSearchResponse{HotelSearchResult: &models.HotelSearchResult{Success: true, Count: 2}}, nil, telemetry.OutcomeOK},
		{"hotels none", hotelSearchResponse{HotelSearchResult: &models.HotelSearchResult{Success: true}}, nil, telemetry.OutcomeEmpty},
		{"hotels failed", hotelSearchResponse{HotelSearchResult: &models.HotelSearchResult{Success: false}}, nil, telemetry.OutcomeError},
		{"hotels with an error text", &hotelSearchResponse{HotelSearchResult: &models.HotelSearchResult{Success: true, Count: 1, Error: "x"}}, nil, telemetry.OutcomeError},
		{"hotels with no embedded result", hotelSearchResponse{}, nil, telemetry.OutcomeOK},
		{"ground with results", groundSearchResponse{GroundSearchResult: &models.GroundSearchResult{Success: true, Count: 2}}, nil, telemetry.OutcomeOK},
		{"ground none", groundSearchResponse{GroundSearchResult: &models.GroundSearchResult{Success: true}}, nil, telemetry.OutcomeEmpty},
		{"ground failed", &groundSearchResponse{GroundSearchResult: &models.GroundSearchResult{Success: false}}, nil, telemetry.OutcomeError},
		{"ground with an error text", groundSearchResponse{GroundSearchResult: &models.GroundSearchResult{Success: true, Count: 1, Error: "x"}}, nil, telemetry.OutcomeError},
		{"a type that cannot say empty", map[string]any{"count": 0}, nil, telemetry.OutcomeOK},
		{"no structured result", nil, nil, telemetry.OutcomeOK},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := usageOutcome(tc.structured, tc.err); got != tc.want {
				t.Fatalf("usageOutcome = %v, want %v", got, tc.want)
			}
		})
	}
}

func okHandler(structured interface{}) ToolHandler {
	return func(context.Context, map[string]any, ElicitFunc, SamplingFunc, ProgressFunc) ([]ContentBlock, interface{}, error) {
		return []ContentBlock{{Type: "text", Text: "ok"}}, structured, nil
	}
}

func TestWrapHandlerCountsEveryCallOnceAtItsFinalReturn(t *testing.T) {
	boom := errors.New("boom")
	cases := []struct {
		name  string
		setup func(s *Server) (context.Context, ToolHandler)
		want  telemetry.Outcome
	}{
		{"a result", func(*Server) (context.Context, ToolHandler) {
			return context.Background(), okHandler(enrichedFlightSearchResult{Success: true, Count: 2})
		}, telemetry.OutcomeOK},
		{"no results", func(*Server) (context.Context, ToolHandler) {
			return context.Background(), okHandler(enrichedFlightSearchResult{Success: true})
		}, telemetry.OutcomeEmpty},
		{"a typed failure", func(*Server) (context.Context, ToolHandler) {
			return context.Background(), okHandler(enrichedFlightSearchResult{Success: false})
		}, telemetry.OutcomeError},
		{"a handler error", func(*Server) (context.Context, ToolHandler) {
			return context.Background(), func(context.Context, map[string]any, ElicitFunc, SamplingFunc, ProgressFunc) ([]ContentBlock, interface{}, error) {
				return nil, nil, boom
			}
		}, telemetry.OutcomeError},
		{"a panic the wrapper recovers", func(*Server) (context.Context, ToolHandler) {
			return context.Background(), func(context.Context, map[string]any, ElicitFunc, SamplingFunc, ProgressFunc) ([]ContentBlock, interface{}, error) {
				panic("handler bug")
			}
		}, telemetry.OutcomeError},
		{"a queue wait that times out", func(s *Server) (context.Context, ToolHandler) {
			for i := 0; i < cap(s.toolSem); i++ {
				s.toolSem <- struct{}{}
			}
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
			t.Cleanup(cancel)
			return ctx, okHandler(enrichedFlightSearchResult{Success: true, Count: 2})
		}, telemetry.OutcomeError},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			calls := captureUsage(t)
			s := NewServer()
			ctx, inner := tc.setup(s)
			_, _, _ = s.wrapHandler("search_flights", inner)(ctx, map[string]any{"origin": "Helsinki"}, nil, nil, nil)
			if len(*calls) != 1 || (*calls)[0] != (usageCall{"search_flights", tc.want}) {
				t.Fatalf("recorded %+v, want exactly one search_flights call with outcome %v", *calls, tc.want)
			}
		})
	}
}
