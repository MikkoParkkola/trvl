package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// A program that embeds the server skips the command line's checks, so the
// server itself must refuse a token check that is unsafe.
func TestListen_RefusesUnsafeTokenCheck(t *testing.T) {
	t.Parallel()
	const public = "https://travel.example.org"
	tests := []struct {
		name    string
		opts    HTTPServerOptions
		wantErr string // empty: the server starts
	}{
		{"no audience", HTTPServerOptions{OAuthIntrospectionURL: "https://idp.example.org/introspect"}, "audience"},
		{"no audience, static token too", HTTPServerOptions{OAuthIntrospectionURL: "https://idp.example.org/introspect", Token: "t"}, "audience"},
		{"audience given", HTTPServerOptions{OAuthIntrospectionURL: "https://idp.example.org/introspect", OAuthAudience: "trvl"}, ""},
		{"audience from public URL", HTTPServerOptions{OAuthIntrospectionURL: "https://idp.example.org/introspect", PublicURL: public}, ""},
		{"unencrypted", HTTPServerOptions{OAuthIntrospectionURL: "http://idp.example.org/introspect", PublicURL: public}, "https"},
		{"unencrypted, localhost as a prefix", HTTPServerOptions{OAuthIntrospectionURL: "http://localhost.example.org/introspect", PublicURL: public}, "https"},
		{"unencrypted on the local network", HTTPServerOptions{OAuthIntrospectionURL: "http://192.168.1.5/introspect", PublicURL: public}, "https"},
		{"unencrypted on localhost", HTTPServerOptions{OAuthIntrospectionURL: "http://localhost:9000/introspect", PublicURL: public}, ""},
		{"unencrypted on localhost with a dot, which a proxy may carry", HTTPServerOptions{OAuthIntrospectionURL: "http://localhost.:9000/introspect", PublicURL: public}, "https"},
		{"unencrypted on 127.0.0.1", HTTPServerOptions{OAuthIntrospectionURL: "http://127.0.0.1:9000/introspect", PublicURL: public}, ""},
		{"unencrypted on ::1", HTTPServerOptions{OAuthIntrospectionURL: "http://[::1]:9000/introspect", PublicURL: public}, ""},
		{"no scheme", HTTPServerOptions{OAuthIntrospectionURL: "idp.example.org/introspect", PublicURL: public}, "https"},
		{"no host", HTTPServerOptions{OAuthIntrospectionURL: "https:///introspect", PublicURL: public}, "https"},
		{"static token only", HTTPServerOptions{Token: "t"}, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			ln, _, err := NewHTTPServerWithOptions(tt.opts).listen()
			if err == nil {
				_ = ln.Close()
			}
			switch {
			case tt.wantErr == "" && err != nil:
				t.Fatalf("listen() = %v, want the server to start", err)
			case tt.wantErr != "" && err == nil:
				t.Fatalf("listen() started the server, want a refusal naming %q", tt.wantErr)
			case tt.wantErr != "" && !strings.Contains(err.Error(), tt.wantErr):
				t.Fatalf("listen() = %q, want it to name %q", err, tt.wantErr)
			}
		})
	}
}

// An address can carry a password or a key; the refusal must not print it.
func TestListen_RefusalHidesSecretsInAddress(t *testing.T) {
	t.Parallel()
	for _, raw := range []string{
		"http://user:hunter2@idp.example.org/introspect?key=hunter2",
		"http://user:hunter2@idp.example.org/%zz",
	} {
		ln, _, err := NewHTTPServerWithOptions(HTTPServerOptions{OAuthIntrospectionURL: raw, OAuthAudience: "trvl"}).listen()
		if err == nil {
			_ = ln.Close()
			t.Errorf("listen() started the server with %q", raw)
			continue
		}
		if strings.Contains(err.Error(), "hunter2") {
			t.Errorf("refusal prints the secret: %v", err)
		}
	}
}

// The audience taken from the public URL is enforced on real requests.
func TestHTTPAuth_AudienceFromPublicURL(t *testing.T) {
	t.Parallel()
	idp := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		_ = json.NewEncoder(w).Encode(map[string]any{
			"active": true, "scope": "trvl:read", "sub": "carol", "aud": r.Form.Get("token"),
		})
	}))
	defer idp.Close()
	hs := NewHTTPServerWithOptions(HTTPServerOptions{
		OAuthIntrospectionURL: idp.URL,
		PublicURL:             "https://travel.example.org",
	})
	for aud, want := range map[string]int{
		"https://travel.example.org/mcp": http.StatusOK,
		"https://other.example.org/mcp":  http.StatusUnauthorized,
		"https://travel.example.org":     http.StatusUnauthorized,
	} {
		body, _ := json.Marshal(Request{JSONRPC: "2.0", ID: float64(1), Method: "initialize"})
		req := httptest.NewRequest(http.MethodPost, "/mcp", bytes.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+aud) // the fake provider echoes it as the audience
		rr := httptest.NewRecorder()
		hs.handleMCP(rr, req)
		if rr.Code != want {
			t.Errorf("token for %q: status %d, want %d", aud, rr.Code, want)
		}
	}
}

type tokenCheckTransport func(*http.Request) (*http.Response, error)

func (f tokenCheckTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// A 307 would send the token again, to an address nobody configured.
func TestHTTPAuth_TokenIsNotSentOnByARedirect(t *testing.T) {
	t.Parallel()
	for _, next := range []string{"http://idp.example.org/v2", "https://other.example.org/v2"} {
		var sent []string
		client := &http.Client{
			// The embedding program's own rule must not bring the redirect back.
			CheckRedirect: func(*http.Request, []*http.Request) error { return nil },
			Transport: tokenCheckTransport(func(r *http.Request) (*http.Response, error) {
				sent = append(sent, r.URL.String())
				resp := activeTokenResponse(r)
				if len(sent) == 1 {
					resp.StatusCode = http.StatusTemporaryRedirect
					resp.Header.Set("Location", next)
				}
				return resp, nil
			}),
		}
		a := NewHTTPAuth(HTTPServerOptions{
			OAuthIntrospectionURL: "https://idp.example.org/v1", OAuthAudience: "trvl", HTTPClient: client,
		})
		if _, ok := a.Authenticate(context.Background(), "tok"); ok || len(sent) != 1 {
			t.Errorf("redirect to %s: accepted = %v, token sent to %v", next, ok, sent)
		}
	}
}

// A program can use HTTPAuth in a server of its own. The same unsafe setups
// accept no OAuth token there, and the token is not sent anywhere.
func TestHTTPAuth_UnsafeTokenCheckAcceptsNoToken(t *testing.T) {
	t.Parallel()
	for _, opts := range []HTTPServerOptions{
		{OAuthIntrospectionURL: "https://idp.example.org/introspect"},
		{OAuthIntrospectionURL: "http://idp.example.org/introspect", OAuthAudience: "trvl"},
	} {
		sent := 0
		opts.ReadToken = "local"
		opts.HTTPClient = &http.Client{Transport: tokenCheckTransport(func(r *http.Request) (*http.Response, error) {
			sent++
			return activeTokenResponse(r), nil
		})}
		a := NewHTTPAuth(opts)
		if _, ok := a.Authenticate(context.Background(), "tok"); ok || sent != 0 {
			t.Errorf("%s: accepted = %v after %d requests, want a refusal and none", opts.OAuthIntrospectionURL, ok, sent)
		}
		if _, ok := a.Authenticate(context.Background(), "local"); !ok {
			t.Errorf("%s: the static token stopped working", opts.OAuthIntrospectionURL)
		}
	}
}

func activeTokenResponse(r *http.Request) *http.Response {
	return &http.Response{
		StatusCode: http.StatusOK, Header: http.Header{}, Request: r,
		Body: io.NopCloser(strings.NewReader(`{"active":true,"scope":"trvl:read","sub":"carol","aud":"trvl"}`)),
	}
}
