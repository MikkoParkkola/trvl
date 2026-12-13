package mcp

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

// MIK-11359, through the real HTTP handler: the subject comes from the token.

func httpWatchHandler(t *testing.T) *HTTPServer {
	t.Helper()
	emptyWatchHome(t)
	introspection := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		w.Header().Set("Content-Type", "application/json")
		switch r.Form.Get("token") {
		case "tok-alice":
			_, _ = fmt.Fprint(w, `{"active":true,"sub":"alice","aud":"trvl-mcp","scope":"trvl:read trvl:write"}`)
		case "tok-bob":
			_, _ = fmt.Fprint(w, `{"active":true,"sub":"bob","aud":"trvl-mcp","scope":"trvl:read trvl:write"}`)
		case "tok-sub-x":
			_, _ = fmt.Fprint(w, `{"active":true,"sub":"x","aud":"trvl-mcp","scope":"trvl:read trvl:write"}`)
		case "tok-client-x":
			_, _ = fmt.Fprint(w, `{"active":true,"client_id":"x","aud":"trvl-mcp","scope":"trvl:read trvl:write"}`)
		case "tok-nosub":
			_, _ = fmt.Fprint(w, `{"active":true,"aud":"trvl-mcp","scope":"trvl:read trvl:write"}`)
		default:
			_, _ = fmt.Fprint(w, `{"active":false}`)
		}
	}))
	t.Cleanup(introspection.Close)
	return NewHTTPServerWithOptions(HTTPServerOptions{
		Token:                 "operator-token",
		OAuthIntrospectionURL: introspection.URL,
		OAuthClientID:         "client-id",
		OAuthClientSecret:     "client-secret",
		OAuthAudience:         "trvl-mcp",
	})
}

func httpStructured(t *testing.T, resp Response) map[string]any {
	t.Helper()
	if resp.Error != nil {
		t.Fatalf("error: %+v", resp.Error)
	}
	raw, _ := json.Marshal(resp.Result)
	var res struct {
		StructuredContent map[string]any `json:"structuredContent"`
	}
	if err := json.Unmarshal(raw, &res); err != nil {
		t.Fatal(err)
	}
	return res.StructuredContent
}

func TestHTTPCallersSeeOnlyTheirOwnWatches(t *testing.T) {
	hs := httpWatchHandler(t)
	created := map[string]string{}
	for token, dest := range map[string]string{"tok-alice": "BCN", "tok-bob": "BCN", "operator-token": "AMS"} {
		resp, status := postHTTPToolCall(t, hs, token, "watch_price", watchPriceArgs(dest))
		if status != http.StatusOK {
			t.Fatalf("%s: status %d", token, status)
		}
		created[token] = asString(httpStructured(t, resp)["watch_id"])
	}
	if created["tok-alice"] == created["tok-bob"] {
		t.Fatal("alice and bob share a watch for the same route")
	}
	for token, want := range created {
		resp, _ := postHTTPToolCall(t, hs, token, "list_watches", nil)
		list, _ := httpStructured(t, resp)["watches"].([]any)
		if len(list) != 1 || asString(list[0].(map[string]any)["id"]) != want {
			t.Errorf("%s lists %v, want only %s", token, list, want)
		}
	}
}

// Static tokens are the operator: the same local subject as stdio and the CLI.
func TestStaticTokenAndStdioShareTheLocalSubject(t *testing.T) {
	hs := httpWatchHandler(t)
	resp, _ := postHTTPToolCall(t, hs, "operator-token", "watch_price", watchPriceArgs("AMS"))
	id := asString(httpStructured(t, resp)["watch_id"])
	got := listedIDs(t, callAs(t, NewServer(), "", "list_watches", nil)) // stdio: no subject
	if len(got) != 1 || got[0] != id {
		t.Fatalf("the stdio subject lists %v, want the operator's watch %s", got, id)
	}
}

func TestOwnerOfAccess(t *testing.T) {
	for name, c := range map[string]struct {
		access RequestAccess
		want   string
	}{
		"oauth subject": {RequestAccess{Subject: "alice", SubjectKind: "sub", Source: "oauth"}, "oauth:sub:alice"},
		"oauth user":    {RequestAccess{Subject: "alice", SubjectKind: "user", Source: "oauth"}, "oauth:user:alice"},
		"oauth client":  {RequestAccess{Subject: "alice", SubjectKind: "client", Source: "oauth"}, "oauth:client:alice"},
		"static token":  {FullAccess("local-token", "static"), ""},
		"read token":    {ReadAccess("read-token", "static"), ""},
		"no auth":       {FullAccess("anonymous", "disabled"), ""},
	} {
		if got := ownerOfAccess(c.access); got != c.want {
			t.Errorf("%s: ownerOfAccess = %q, want %q", name, got, c.want)
		}
	}
}
