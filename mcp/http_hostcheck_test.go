package mcp

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func hostGuardStatus(t *testing.T, h *HTTPServer, path, host, origin string) int {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(`{}`))
	req.Host = host
	if origin != "" {
		req.Header.Set("Origin", origin)
	}
	rec := httptest.NewRecorder()
	h.hostGuard(h.newMux()).ServeHTTP(rec, req)
	return rec.Code
}

func TestHostGuardRefusesForeignHostBeforeAuth(t *testing.T) {
	h := NewHTTPServerWithOptions(HTTPServerOptions{Port: 8787, Token: "secret"})
	for _, path := range []string{"/mcp", "/dashboard", "/health"} {
		for _, host := range []string{"evil.example:8787", "evil.example", "localhost:9999", "127.0.0.1", ""} {
			if got := hostGuardStatus(t, h, path, host, ""); got != http.StatusForbidden {
				t.Errorf("%s with Host %q = %d, want 403", path, host, got)
			}
		}
	}
}

func TestHostGuardAcceptsLoopbackOnBoundPort(t *testing.T) {
	h := NewHTTPServerWithOptions(HTTPServerOptions{Port: 8787, Token: "secret"})
	for _, host := range []string{"localhost:8787", "LOCALHOST:8787", "127.0.0.1:8787", "[::1]:8787"} {
		// No bearer token: the request must reach auth and get 401, not 403.
		if got := hostGuardStatus(t, h, "/mcp", host, ""); got != http.StatusUnauthorized {
			t.Errorf("Host %q = %d, want 401 (reached auth)", host, got)
		}
		if got := hostGuardStatus(t, h, "/health", host, ""); got != http.StatusOK {
			t.Errorf("/health Host %q = %d, want 200", host, got)
		}
	}
}

func TestHostGuardAcceptsConfiguredHostAndPublicURL(t *testing.T) {
	h := NewHTTPServerWithOptions(HTTPServerOptions{
		Host:                  "0.0.0.0",
		Port:                  8787,
		OAuthIntrospectionURL: "https://auth.example/introspect",
		PublicURL:             "https://trvl.example.com",
	})
	if got := hostGuardStatus(t, h, "/health", "trvl.example.com", ""); got != http.StatusOK {
		t.Errorf("public host = %d, want 200", got)
	}
	if got := hostGuardStatus(t, h, "/health", "localhost:8787", ""); got != http.StatusOK {
		t.Errorf("loopback with OAuth remote bind = %d, want 200", got)
	}
	if got := hostGuardStatus(t, h, "/health", "evil.example", ""); got != http.StatusForbidden {
		t.Errorf("foreign host with OAuth remote bind = %d, want 403", got)
	}

	named := NewHTTPServerWithOptions(HTTPServerOptions{Host: "trvl.lan", Port: 8787, Token: "x"})
	if got := hostGuardStatus(t, named, "/health", "trvl.lan:8787", ""); got != http.StatusOK {
		t.Errorf("configured --host = %d, want 200", got)
	}
}

func TestHostGuardOriginOnMCP(t *testing.T) {
	h := NewHTTPServerWithOptions(HTTPServerOptions{
		Port:                  8787,
		OAuthIntrospectionURL: "https://auth.example/introspect",
		PublicURL:             "https://trvl.example.com",
	})
	cases := map[string]int{
		"":                         http.StatusUnauthorized,
		"http://localhost:3000":    http.StatusUnauthorized,
		"https://trvl.example.com": http.StatusUnauthorized,
		"https://evil.example":     http.StatusForbidden,
		"null":                     http.StatusForbidden,
	}
	for origin, want := range cases {
		if got := hostGuardStatus(t, h, "/mcp", "localhost:8787", origin); got != want {
			t.Errorf("Origin %q = %d, want %d", origin, got, want)
		}
	}
	// Origin is only enforced on /mcp.
	if got := hostGuardStatus(t, h, "/health", "localhost:8787", "https://evil.example"); got != http.StatusOK {
		t.Errorf("/health with foreign Origin = %d, want 200", got)
	}
}
