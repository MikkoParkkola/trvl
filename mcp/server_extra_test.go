package mcp

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/testutil"
)

// --- HTTP handler tests ---

func TestHTTPHandler_POST_Initialize(t *testing.T) {
	t.Parallel()
	hs := NewHTTPServer(0)

	req := Request{JSONRPC: "2.0", ID: float64(1), Method: "initialize"}
	body, _ := json.Marshal(req)

	rr := httptest.NewRecorder()
	httpReq := httptest.NewRequest("POST", "/mcp", bytes.NewReader(body))
	httpReq.Header.Set("Content-Type", "application/json")

	hs.handleMCP(rr, httpReq)

	if rr.Code != 200 {
		t.Fatalf("status = %d, want 200", rr.Code)
	}

	var resp Response
	if err := json.Unmarshal(rr.Body.Bytes(), &resp); err != nil {
		t.Fatalf("unmarshal response: %v", err)
	}
	if resp.Error != nil {
		t.Fatalf("unexpected error: %+v", resp.Error)
	}
	if resp.ID != float64(1) {
		t.Errorf("id = %v, want 1", resp.ID)
	}
}

func TestHTTPHandler_POST_RequiresBearerTokenWhenConfigured(t *testing.T) {
	t.Parallel()
	hs := NewHTTPServerWithOptions(HTTPServerOptions{Port: 0, Token: "secret-token"})

	req := Request{JSONRPC: "2.0", ID: float64(1), Method: "initialize"}
	body, _ := json.Marshal(req)

	rr := httptest.NewRecorder()
	httpReq := httptest.NewRequest("POST", "/mcp", bytes.NewReader(body))
	hs.handleMCP(rr, httpReq)
	if rr.Code != http.StatusUnauthorized {
		t.Fatalf("status without token = %d, want %d", rr.Code, http.StatusUnauthorized)
	}

	rr = httptest.NewRecorder()
	httpReq = httptest.NewRequest("POST", "/mcp", bytes.NewReader(body))
	httpReq.Header.Set("Authorization", "Bearer secret-token")
	hs.handleMCP(rr, httpReq)
	if rr.Code != http.StatusOK {
		t.Fatalf("status with token = %d, want %d", rr.Code, http.StatusOK)
	}
}

func TestHTTPHandler_POST_ReadTokenDeniesMutatingTool(t *testing.T) {
	homeDir := t.TempDir()
	t.Setenv("HOME", homeDir)
	t.Setenv("USERPROFILE", homeDir)
	hs := NewHTTPServerWithOptions(HTTPServerOptions{
		Port:       0,
		ReadToken:  "read-token",
		WriteToken: "write-token",
	})

	resp, status := postHTTPToolCall(t, hs, "read-token", "update_preferences", map[string]any{
		"display_currency": "EUR",
	})
	if status != http.StatusForbidden {
		t.Fatalf("status = %d, want 403 (RFC 6750 §3.1 insufficient_scope)", status)
	}
	if resp.Error == nil {
		t.Fatalf("expected permission error, got result %#v", resp.Result)
	}
	if resp.Error.Code != -32001 {
		t.Fatalf("error code = %d, want -32001", resp.Error.Code)
	}
	if !strings.Contains(resp.Error.Message, "requires trvl:write") {
		t.Fatalf("error message = %q, want write-scope denial", resp.Error.Message)
	}
}

func TestHTTPHandler_POST_WriteTokenAllowsMutatingTool(t *testing.T) {
	homeDir := t.TempDir()
	t.Setenv("HOME", homeDir)
	t.Setenv("USERPROFILE", homeDir)
	hs := NewHTTPServerWithOptions(HTTPServerOptions{
		Port:       0,
		ReadToken:  "read-token",
		WriteToken: "write-token",
	})

	resp, status := postHTTPToolCall(t, hs, "write-token", "update_preferences", map[string]any{
		"display_currency": "EUR",
	})
	if status != http.StatusOK {
		t.Fatalf("status = %d, want 200", status)
	}
	if resp.Error != nil {
		t.Fatalf("unexpected error: %+v", resp.Error)
	}
}

func TestHTTPHandler_POST_ReadTokenAllowsReadOnlyTravelRoute(t *testing.T) {
	homeDir := t.TempDir()
	t.Setenv("HOME", homeDir)
	t.Setenv("USERPROFILE", homeDir)
	hs := NewHTTPServerWithOptions(HTTPServerOptions{
		Port:      0,
		ReadToken: "read-token",
	})

	resp, status := postHTTPToolCall(t, hs, "read-token", "travel", map[string]any{
		"intent": "get_preferences",
	})
	if status != http.StatusOK {
		t.Fatalf("status = %d, want 200", status)
	}
	if resp.Error != nil {
		t.Fatalf("unexpected error: %+v", resp.Error)
	}
}

func TestHTTPHandler_POST_OAuthIntrospectionScopes(t *testing.T) {
	homeDir := t.TempDir()
	t.Setenv("HOME", homeDir)
	t.Setenv("USERPROFILE", homeDir)
	introspection := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if gotUser, gotPass, ok := r.BasicAuth(); !ok || gotUser != "client-id" || gotPass != "client-secret" {
			t.Fatalf("BasicAuth = %q/%q/%v, want configured client credentials", gotUser, gotPass, ok)
		}
		if err := r.ParseForm(); err != nil {
			t.Fatalf("ParseForm: %v", err)
		}
		token := r.Form.Get("token")
		w.Header().Set("Content-Type", "application/json")
		switch token {
		case "oauth-read":
			_, _ = fmt.Fprint(w, `{"active":true,"sub":"reader","aud":"trvl-mcp","scope":"trvl:read"}`)
		case "oauth-write":
			_, _ = fmt.Fprint(w, `{"active":true,"sub":"writer","aud":"trvl-mcp","scope":"trvl:read trvl:write"}`)
		default:
			_, _ = fmt.Fprint(w, `{"active":false}`)
		}
	}))
	defer introspection.Close()

	hs := NewHTTPServerWithOptions(HTTPServerOptions{
		Port:                  0,
		OAuthIntrospectionURL: introspection.URL,
		OAuthClientID:         "client-id",
		OAuthClientSecret:     "client-secret",
		OAuthAudience:         "trvl-mcp",
	})

	readResp, status := postHTTPToolCall(t, hs, "oauth-read", "get_preferences", nil)
	if status != http.StatusOK || readResp.Error != nil {
		t.Fatalf("read token status=%d error=%+v", status, readResp.Error)
	}

	deniedResp, status := postHTTPToolCall(t, hs, "oauth-read", "update_preferences", map[string]any{"display_currency": "EUR"})
	if status != http.StatusForbidden {
		t.Fatalf("denied status = %d, want 403 (RFC 6750 §3.1 insufficient_scope)", status)
	}
	if deniedResp.Error == nil || !strings.Contains(deniedResp.Error.Message, "requires trvl:write") {
		t.Fatalf("denied error = %+v, want write-scope denial", deniedResp.Error)
	}

	writeResp, status := postHTTPToolCall(t, hs, "oauth-write", "update_preferences", map[string]any{"display_currency": "EUR"})
	if status != http.StatusOK || writeResp.Error != nil {
		t.Fatalf("write token status=%d error=%+v", status, writeResp.Error)
	}

	inactiveResp, inactiveStatus := postHTTPToolCall(t, hs, "inactive", "get_preferences", nil)
	if inactiveStatus != http.StatusUnauthorized {
		t.Fatalf("inactive status = %d, want 401; resp=%+v", inactiveStatus, inactiveResp)
	}
}

func postHTTPToolCall(t *testing.T, hs *HTTPServer, token, name string, args map[string]any) (Response, int) {
	t.Helper()
	params := ToolCallParams{Name: name, Arguments: args}
	paramsJSON, err := json.Marshal(params)
	if err != nil {
		t.Fatalf("marshal params: %v", err)
	}
	req := Request{JSONRPC: "2.0", ID: float64(1), Method: "tools/call", Params: paramsJSON}
	body, err := json.Marshal(req)
	if err != nil {
		t.Fatalf("marshal request: %v", err)
	}
	rr := httptest.NewRecorder()
	httpReq := httptest.NewRequest("POST", "/mcp", bytes.NewReader(body))
	if token != "" {
		httpReq.Header.Set("Authorization", "Bearer "+token)
	}
	hs.handleMCP(rr, httpReq)
	var resp Response
	if rr.Body.Len() > 0 && strings.Contains(rr.Header().Get("Content-Type"), "application/json") {
		if err := json.Unmarshal(rr.Body.Bytes(), &resp); err != nil {
			t.Fatalf("unmarshal response body %q: %v", rr.Body.String(), err)
		}
	}
	return resp, rr.Code
}

func TestHTTPHandler_POST_ToolsList(t *testing.T) {
	t.Parallel()
	hs := NewHTTPServer(0)

	req := Request{JSONRPC: "2.0", ID: float64(2), Method: "tools/list"}
	body, _ := json.Marshal(req)

	rr := httptest.NewRecorder()
	httpReq := httptest.NewRequest("POST", "/mcp", bytes.NewReader(body))

	hs.handleMCP(rr, httpReq)

	var resp Response
	_ = json.Unmarshal(rr.Body.Bytes(), &resp)
	if resp.Error != nil {
		t.Fatalf("error: %+v", resp.Error)
	}

	resultJSON, _ := json.Marshal(resp.Result)
	var result ToolsListResult
	_ = json.Unmarshal(resultJSON, &result)

	if len(result.Tools) != 1 {
		t.Errorf("expected compact tools/list to advertise 1 tool, got %d", len(result.Tools))
	}
	if len(result.Tools) == 1 && result.Tools[0].Name != "travel" {
		t.Errorf("expected compact tools/list to advertise travel, got %q", result.Tools[0].Name)
	}
}

func TestHTTPHandler_POST_ToolsCall(t *testing.T) {
	t.Parallel()
	testutil.RequireLiveIntegration(t)
	hs := NewHTTPServer(0)

	params := ToolCallParams{
		Name: "search_flights",
		Arguments: map[string]any{
			"origin":         "HEL",
			"destination":    "NRT",
			"departure_date": "2026-06-15",
		},
	}
	req := Request{JSONRPC: "2.0", ID: float64(3), Method: "tools/call"}
	paramsJSON, _ := json.Marshal(params)
	req.Params = paramsJSON
	body, _ := json.Marshal(req)

	rr := httptest.NewRecorder()
	httpReq := httptest.NewRequest("POST", "/mcp", bytes.NewReader(body))

	hs.handleMCP(rr, httpReq)

	var resp Response
	_ = json.Unmarshal(rr.Body.Bytes(), &resp)
	if resp.Error != nil {
		t.Fatalf("error: %+v", resp.Error)
	}
}

func TestHTTPHandler_GET_NotAllowed(t *testing.T) {
	t.Parallel()
	hs := NewHTTPServer(0)

	rr := httptest.NewRecorder()
	httpReq := httptest.NewRequest("GET", "/mcp", nil)

	hs.handleMCP(rr, httpReq)

	if rr.Code != http.StatusMethodNotAllowed {
		t.Errorf("status = %d, want %d", rr.Code, http.StatusMethodNotAllowed)
	}
}

func TestHTTPHandler_OPTIONS_CORS(t *testing.T) {
	t.Parallel()
	hs := NewHTTPServer(0)

	rr := httptest.NewRecorder()
	httpReq := httptest.NewRequest("OPTIONS", "/mcp", nil)
	httpReq.Header.Set("Origin", "http://localhost:3000")

	hs.handleMCP(rr, httpReq)

	if rr.Code != http.StatusNoContent {
		t.Errorf("status = %d, want %d", rr.Code, http.StatusNoContent)
	}

	if rr.Header().Get("Access-Control-Allow-Origin") != "http://localhost:3000" {
		t.Errorf("CORS Allow-Origin = %q, want http://localhost:3000", rr.Header().Get("Access-Control-Allow-Origin"))
	}
	if rr.Header().Get("Access-Control-Allow-Methods") != "POST, OPTIONS" {
		t.Error("missing CORS Allow-Methods header")
	}
}

func TestHTTPHandler_CORS_RejectsNonLocalhost(t *testing.T) {
	t.Parallel()
	hs := NewHTTPServer(0)

	rr := httptest.NewRecorder()
	httpReq := httptest.NewRequest("OPTIONS", "/mcp", nil)
	httpReq.Header.Set("Origin", "https://evil.com")

	hs.handleMCP(rr, httpReq)

	if rr.Header().Get("Access-Control-Allow-Origin") != "" {
		t.Errorf("CORS should not allow non-localhost origin, got %q", rr.Header().Get("Access-Control-Allow-Origin"))
	}
}

func TestHTTPHandler_POST_InvalidJSON(t *testing.T) {
	t.Parallel()
	hs := NewHTTPServer(0)

	rr := httptest.NewRecorder()
	httpReq := httptest.NewRequest("POST", "/mcp", bytes.NewReader([]byte("not json")))

	hs.handleMCP(rr, httpReq)

	// Should return 200 with a JSON-RPC parse error.
	if rr.Code != 200 {
		t.Fatalf("status = %d, want 200", rr.Code)
	}

	var resp Response
	if err := json.Unmarshal(rr.Body.Bytes(), &resp); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if resp.Error == nil {
		t.Fatal("expected parse error")
	}
	if resp.Error.Code != -32700 {
		t.Errorf("error code = %d, want -32700", resp.Error.Code)
	}
}

func TestHTTPHandler_POST_Notification(t *testing.T) {
	t.Parallel()
	hs := NewHTTPServer(0)

	req := Request{JSONRPC: "2.0", Method: "notifications/initialized"}
	body, _ := json.Marshal(req)

	rr := httptest.NewRecorder()
	httpReq := httptest.NewRequest("POST", "/mcp", bytes.NewReader(body))

	hs.handleMCP(rr, httpReq)

	// Notifications return 204 No Content.
	if rr.Code != http.StatusNoContent {
		t.Errorf("status = %d, want %d", rr.Code, http.StatusNoContent)
	}
}

func TestHTTPHandler_Health(t *testing.T) {
	t.Parallel()
	hs := NewHTTPServer(0)

	rr := httptest.NewRecorder()
	httpReq := httptest.NewRequest("GET", "/health", nil)

	hs.handleHealth(rr, httpReq)

	if rr.Code != 200 {
		t.Fatalf("status = %d, want 200", rr.Code)
	}

	var result map[string]interface{}
	if err := json.Unmarshal(rr.Body.Bytes(), &result); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if result["status"] != "ok" {
		t.Errorf("status = %q, want ok", result["status"])
	}
	if result["server"] != "trvl" {
		t.Errorf("server = %q, want trvl", result["server"])
	}
	if result["version"] != serverVersion {
		t.Errorf("version = %q, want %q", result["version"], serverVersion)
	}
	tools, ok := result["tools"].(float64)
	if !ok || tools < 1 {
		t.Errorf("tools = %v, want positive number", result["tools"])
	}
}

// --- Tool parameter validation ---

func TestToolsCall_InvalidParams(t *testing.T) {
	t.Parallel()
	s := NewServer()

	req := &Request{
		JSONRPC: "2.0",
		ID:      float64(1),
		Method:  "tools/call",
		Params:  json.RawMessage(`"not a valid params object"`),
	}

	resp := s.HandleRequest(req)
	if resp.Error == nil {
		t.Fatal("expected error for invalid params")
	}
	if resp.Error.Code != -32602 {
		t.Errorf("error code = %d, want -32602", resp.Error.Code)
	}
}

func TestToolsCall_UnknownToolDirect(t *testing.T) {
	t.Parallel()
	s := NewServer()

	params := ToolCallParams{Name: "nonexistent"}
	raw, _ := json.Marshal(params)

	req := &Request{
		JSONRPC: "2.0",
		ID:      float64(1),
		Method:  "tools/call",
		Params:  raw,
	}

	resp := s.HandleRequest(req)
	if resp.Error == nil {
		t.Fatal("expected error for unknown tool")
	}
	if !strings.Contains(resp.Error.Message, "unknown tool") {
		t.Errorf("error message = %q", resp.Error.Message)
	}
}

// --- Multiple sequential HTTP requests ---

func TestHTTPHandler_SequentialRequests(t *testing.T) {
	t.Parallel()
	hs := NewHTTPServer(0)

	// Initialize -> tools/list -> tools/call.
	methods := []string{"initialize", "tools/list"}
	for i, method := range methods {
		req := Request{JSONRPC: "2.0", ID: float64(i + 1), Method: method}
		body, _ := json.Marshal(req)

		rr := httptest.NewRecorder()
		httpReq := httptest.NewRequest("POST", "/mcp", bytes.NewReader(body))
		hs.handleMCP(rr, httpReq)

		var resp Response
		_ = json.Unmarshal(rr.Body.Bytes(), &resp)
		if resp.Error != nil {
			t.Fatalf("request %d (%s) error: %+v", i+1, method, resp.Error)
		}
	}
}

// --- Large payload ---

func TestHTTPHandler_LargePayload(t *testing.T) {
	t.Parallel()
	hs := NewHTTPServer(0)

	// Create a tool call with a large arguments map.
	args := make(map[string]any)
	for i := range 100 {
		args[strings.Repeat("k", 50)+string(rune(i+'a'))] = strings.Repeat("v", 200)
	}

	params := ToolCallParams{Name: "search_flights", Arguments: args}
	req := Request{JSONRPC: "2.0", ID: float64(1), Method: "tools/call"}
	paramsJSON, _ := json.Marshal(params)
	req.Params = paramsJSON
	body, _ := json.Marshal(req)

	rr := httptest.NewRecorder()
	httpReq := httptest.NewRequest("POST", "/mcp", bytes.NewReader(body))
	hs.handleMCP(rr, httpReq)

	if rr.Code != 200 {
		t.Errorf("status = %d, want 200", rr.Code)
	}

	// Response should be valid JSON.
	var resp Response
	if err := json.Unmarshal(rr.Body.Bytes(), &resp); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
}

// --- All four tool handlers ---

func TestAllToolHandlers(t *testing.T) {
	t.Parallel()
	testutil.RequireLiveIntegration(t)
	handlers := []struct {
		name     string
		args     map[string]any
		mayError bool // true if the handler may return an error (e.g., fake hotel ID)
	}{
		{"search_flights", map[string]any{"origin": "HEL", "destination": "NRT", "departure_date": "2026-06-15"}, true},
		{"search_dates", map[string]any{"origin": "HEL", "destination": "NRT", "start_date": "2026-06-01", "end_date": "2026-06-30"}, true},
		{"search_hotels", map[string]any{"location": "Helsinki", "check_in": "2026-06-15", "check_out": "2026-06-18"}, true},
		{"hotel_prices", map[string]any{"hotel_id": "/g/abc", "check_in": "2026-06-15", "check_out": "2026-06-18"}, true},
	}

	for _, tt := range handlers {
		t.Run(tt.name, func(t *testing.T) {
			s := NewServer()
			handler, ok := s.handlers[tt.name]
			if !ok {
				t.Fatalf("handler not found for %s", tt.name)
			}

			content, structured, err := handler(context.Background(), tt.args, nil, nil, nil)
			if err != nil {
				if tt.mayError {
					// Expected: fake hotel ID may fail with real API.
					return
				}
				t.Fatalf("handler error: %v", err)
			}

			if len(content) == 0 {
				t.Fatal("expected content blocks")
			}

			// First content block should be the summary (for user).
			if content[0].Type != "text" {
				t.Errorf("first content block type = %q, want text", content[0].Type)
			}
			if content[0].Annotations == nil {
				t.Error("first content block should have annotations")
			}

			// Second content block should be JSON (for assistant).
			if len(content) >= 2 {
				var parsed map[string]any
				if err := json.Unmarshal([]byte(content[1].Text), &parsed); err != nil {
					t.Fatalf("second content block is not valid JSON: %v", err)
				}
			}

			// Structured content should be non-nil.
			if structured == nil {
				t.Error("expected structured content to be non-nil")
			}
		})
	}
}

func TestAllToolHandlers_NilArgs(t *testing.T) {
	t.Parallel()
	tools := []string{"search_flights", "search_dates", "search_hotels", "hotel_prices", "hotel_reviews"}
	s := NewServer()

	for _, name := range tools {
		t.Run(name, func(t *testing.T) {
			handler := s.handlers[name]
			// All handlers should return an error for nil args (missing required fields).
			_, _, err := handler(context.Background(), nil, nil, nil, nil)
			if err == nil {
				t.Error("expected error for nil args")
			}
		})
	}
}

// --- Tool definitions ---

func TestToolDefinitions(t *testing.T) {
	t.Parallel()
	s := NewServer()

	for _, tool := range s.tools {
		t.Run(tool.Name, func(t *testing.T) {
			if tool.Description == "" {
				t.Error("empty description")
			}
			if tool.InputSchema.Type != "object" {
				t.Errorf("schema type = %q, want object", tool.InputSchema.Type)
			}
			// Tools that take no input (e.g. get_preferences) may have zero
			// properties and zero required fields — that is intentional.
			if len(tool.InputSchema.Properties) == 0 && len(tool.InputSchema.Required) > 0 {
				t.Error("required fields listed but no properties defined")
			}

			// Verify all required fields exist in properties.
			for _, req := range tool.InputSchema.Required {
				if _, ok := tool.InputSchema.Properties[req]; !ok {
					t.Errorf("required field %q not in properties", req)
				}
			}
		})
	}
}

// --- marshalResult (via buildAnnotatedContentBlocks) ---

func TestBuildAnnotatedContentBlocks(t *testing.T) {
	t.Parallel()
	blocks, err := buildAnnotatedContentBlocks("Test summary", map[string]string{"key": "value"})
	if err != nil {
		t.Fatalf("error: %v", err)
	}
	if len(blocks) != 2 {
		t.Fatalf("expected 2 blocks, got %d", len(blocks))
	}

	// Summary block.
	if blocks[0].Text != "Test summary" {
		t.Errorf("summary = %q", blocks[0].Text)
	}
	if blocks[0].Annotations == nil {
		t.Fatal("summary should have annotations")
	}
	if blocks[0].Annotations.Priority != 1.0 {
		t.Errorf("summary priority = %f, want 1.0", blocks[0].Annotations.Priority)
	}
	if len(blocks[0].Annotations.Audience) == 0 || blocks[0].Annotations.Audience[0] != "user" {
		t.Errorf("summary audience = %v, want [user]", blocks[0].Annotations.Audience)
	}

	// JSON block.
	if !strings.Contains(blocks[1].Text, "key") {
		t.Error("JSON block should contain key")
	}
	if blocks[1].Annotations == nil {
		t.Fatal("JSON block should have annotations")
	}
	if blocks[1].Annotations.Priority != 0.5 {
		t.Errorf("JSON priority = %f, want 0.5", blocks[1].Annotations.Priority)
	}
	if len(blocks[1].Annotations.Audience) == 0 || blocks[1].Annotations.Audience[0] != "assistant" {
		t.Errorf("JSON audience = %v, want [assistant]", blocks[1].Annotations.Audience)
	}
}

// --- Stdio edge cases ---

func TestServeStdio_EmptyInput(t *testing.T) {
	t.Parallel()
	s := NewServer()
	in := bytes.NewBufferString("")
	out := &bytes.Buffer{}

	err := s.ServeStdio(in, out)
	if err != nil {
		t.Fatalf("error: %v", err)
	}
	if out.Len() != 0 {
		t.Errorf("expected no output, got %q", out.String())
	}
}

func TestServeStdio_ManyEmptyLines(t *testing.T) {
	t.Parallel()
	s := NewServer()
	in := bytes.NewBufferString("\n\n\n\n\n")
	out := &bytes.Buffer{}

	err := s.ServeStdio(in, out)
	if err != nil {
		t.Fatalf("error: %v", err)
	}
	if out.Len() != 0 {
		t.Errorf("expected no output, got %q", out.String())
	}
}

// One message over the limit gets an error, and the server goes on (#1133). The
// end of the long line and the next message arrive in the same write, so a
// reader that loses the start of the next message fails here.
func TestServeStdio_TooLongMessageDoesNotEndTheServer(t *testing.T) {
	t.Parallel()
	ping := `{"jsonrpc":"2.0","id":3,"method":"ping"}`
	tail := strings.Repeat("a", 100_000)
	in := io.MultiReader(
		strings.NewReader(`{"jsonrpc":"2.0","id":2,"method":"tools/list","params":{"note":"`),
		strings.NewReader(strings.Repeat("a", maxMessageBytes)),
		strings.NewReader(tail+"\"}}\n"+ping+"\n"),
	)
	out := &bytes.Buffer{}

	if err := NewServer().ServeStdio(in, out); err != nil {
		t.Fatalf("error: %v", err)
	}
	if got := strings.Count(out.String(), `"id":2,"error":{"code":-32600,"message":"message too long`); got != 1 {
		t.Errorf("%d errors that name the long message, want 1:\n%s", got, out.String())
	}
	if !strings.Contains(out.String(), `"id":3`) {
		t.Errorf("the message after the long one got no answer:\n%s", out.String())
	}
}

func TestIDInPrefix(t *testing.T) {
	t.Parallel()
	for prefix, want := range map[string]any{
		`{"jsonrpc":"2.0","id":7,"method":"tools/call","params":{"note":"aaa`: float64(7),
		`{"id":"x-1","params":"aaa`:     "x-1",
		`{"params":{"id":5,"note":"aaa`: nil, // not the request's own id
		`{"id":{"a":1},"params":"aaa`:   nil,
		`{"jsonrpc":"2.0"}`:             nil,
		`[{"id":1,"params":"aaa`:        nil,
		`aaa`:                           nil,
	} {
		if got := idInPrefix([]byte(prefix)); got != want {
			t.Errorf("%s: id %v, want %v", prefix, got, want)
		}
	}
}

func TestReadMessage(t *testing.T) {
	t.Parallel()
	limit := strings.Repeat("b", maxMessageBytes)
	r := bufio.NewReaderSize(strings.NewReader("one\r\n\n"+limit+"\n"+limit+"b\nlast"), 64)
	for i, want := range []struct {
		line    string
		tooLong bool
		err     error
	}{{"one", false, nil}, {"", false, nil}, {limit, false, nil}, {limit, true, nil}, {"last", false, io.EOF}} {
		line, tooLong, err := readMessage(r)
		if want.tooLong {
			line, want.line = nil, "" // only the beginning is kept, however the reads fell
		}
		if string(line) != want.line || tooLong != want.tooLong || err != want.err {
			t.Errorf("message %d: %d bytes, too long %v, err %v; want %d bytes, %v, %v",
				i, len(line), tooLong, err, len(want.line), want.tooLong, want.err)
		}
	}
}

// --- writeJSON ---
