package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/telemetry"
)

func TestRoutedCallIsCountedOnceUnderItsTarget(t *testing.T) {
	calls := captureUsage(t)
	s := NewServer()
	// A target with no required arguments, answered by a stand-in so the test
	// stays offline.
	s.handlers["list_watches"] = s.wrapHandler("list_watches", okHandler(map[string]any{"watches": []any{}}))

	_, _, err := s.handleTravel(context.Background(), map[string]any{"intent": "list_watches"}, nil, nil, nil)
	if err != nil {
		t.Fatalf("travel: %v", err)
	}
	if len(*calls) != 1 || (*calls)[0] != (usageCall{"list_watches", telemetry.OutcomeOK}) {
		t.Fatalf("recorded %+v, want exactly list_watches once and never travel", *calls)
	}
}

func TestCountOnlyCountsAndChangesNothingElse(t *testing.T) {
	boom := errors.New("boom")
	s := NewServer()
	wantContent := []ContentBlock{{Type: "text", Text: "airports"}}
	wantStructured := map[string]any{"airports": []any{}}

	calls := captureUsage(t)
	inner := func(context.Context, map[string]any, ElicitFunc, SamplingFunc, ProgressFunc) ([]ContentBlock, interface{}, error) {
		return wantContent, wantStructured, nil
	}
	content, structured, err := s.countOnly("lookup_airports", inner)(context.Background(), map[string]any{"query": "Helsinki"}, nil, nil, nil)
	if err != nil || len(content) != 1 || content[0].Text != "airports" {
		t.Fatalf("content = %+v, err = %v: the handler's reply must pass through", content, err)
	}
	if m, ok := structured.(map[string]any); !ok || len(m) != 1 {
		t.Fatalf("structured = %#v, want the handler's own value", structured)
	}
	if len(*calls) != 1 || (*calls)[0] != (usageCall{"lookup_airports", telemetry.OutcomeOK}) {
		t.Fatalf("recorded %+v", *calls)
	}

	failing := func(context.Context, map[string]any, ElicitFunc, SamplingFunc, ProgressFunc) ([]ContentBlock, interface{}, error) {
		return nil, nil, boom
	}
	if _, _, err := s.countOnly("lookup_airports", failing)(context.Background(), nil, nil, nil, nil); !errors.Is(err, boom) {
		t.Fatalf("err = %v, want the handler's own error", err)
	}
	if got := (*calls)[len(*calls)-1]; got != (usageCall{"lookup_airports", telemetry.OutcomeError}) {
		t.Fatalf("last recorded %+v, want an error", got)
	}
}

func TestLookupAirportsIsRegisteredThroughTheCounter(t *testing.T) {
	calls := captureUsage(t)
	s := NewServer()
	if _, _, err := s.handlers["lookup_airports"](context.Background(), map[string]any{"query": "HEL"}, nil, nil, nil); err != nil {
		t.Fatalf("lookup_airports: %v", err)
	}
	if len(*calls) != 1 || (*calls)[0].name != "lookup_airports" {
		t.Fatalf("recorded %+v, want lookup_airports once", *calls)
	}
}

func TestWrapHandlerKeepsTheHandlersOutcomeWhenTheReplyCannotBeCopied(t *testing.T) {
	calls := captureUsage(t)
	s := NewServer()
	// A value that cannot be copied: the wrapper fails after the handler
	// answered, but the handler's own outcome is what counts.
	inner := okHandler(map[string]any{"unencodable": make(chan int)})
	_, _, err := s.wrapHandler("get_weather", inner)(context.Background(), nil, nil, nil, nil)
	if err == nil {
		t.Fatal("control: copying an unencodable reply must fail")
	}
	if len(*calls) != 1 || (*calls)[0] != (usageCall{"get_weather", telemetry.OutcomeOK}) {
		t.Fatalf("recorded %+v, want the handler's own ok outcome", *calls)
	}
}

func TestCountOnlyCountsAPanickingHandler(t *testing.T) {
	calls := captureUsage(t)
	s := NewServer()
	inner := func(context.Context, map[string]any, ElicitFunc, SamplingFunc, ProgressFunc) ([]ContentBlock, interface{}, error) {
		panic("handler bug")
	}
	func() {
		defer func() { _ = recover() }() // the caller's own recovery, as the transport has
		_, _, _ = s.countOnly("lookup_airports", inner)(context.Background(), nil, nil, nil, nil)
	}()
	if len(*calls) != 1 || (*calls)[0] != (usageCall{"lookup_airports", telemetry.OutcomeError}) {
		t.Fatalf("recorded %+v, want one error for the panicking handler", *calls)
	}
}

func TestCountedCapabilitiesAreTheSharedApprovedList(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "cmd", "trvl-telemetry", "capabilities.json"))
	if err != nil {
		t.Fatalf("read capabilities: %v", err)
	}
	var listed []string
	if err := json.Unmarshal(data, &listed); err != nil {
		t.Fatalf("parse capabilities: %v", err)
	}
	var registered []string
	for name := range NewServer().handlers {
		if name != "travel" {
			registered = append(registered, name)
		}
	}
	registered = append(registered, "other")
	sort.Strings(registered)
	sort.Strings(listed)
	if len(registered) != len(listed) {
		t.Fatalf("server registers %d countable names plus other, the file lists %d", len(registered)-1, len(listed))
	}
	for i := range registered {
		if registered[i] != listed[i] {
			t.Fatalf("name %d: server has %q, file has %q", i, registered[i], listed[i])
		}
	}
}
