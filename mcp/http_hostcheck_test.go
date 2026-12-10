package mcp

import (
	"bufio"
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// hostGuardStatus sends one request through the handler ListenAndServe installs.
// origins are added as separate Origin header values (none = header absent).
func hostGuardStatus(t *testing.T, h *HTTPServer, path, host string, origins ...string) int {
	t.Helper()
	return hostGuardStatusFrom(t, h, path, host, nil, origins...)
}

func hostGuardStatusFrom(t *testing.T, h *HTTPServer, path, host string, local net.IP, origins ...string) int {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(`{}`))
	req.Host = host
	for _, o := range origins {
		req.Header.Add("Origin", o)
	}
	if local != nil {
		req = req.WithContext(context.WithValue(req.Context(), http.LocalAddrContextKey, &net.TCPAddr{IP: local, Port: h.port}))
	}
	rec := httptest.NewRecorder()
	h.handler().ServeHTTP(rec, req)
	return rec.Code
}

func TestHostGuardRefusesForeignHostBeforeAuth(t *testing.T) {
	h := NewHTTPServerWithOptions(HTTPServerOptions{Port: 8787, Token: "secret"})
	for _, path := range []string{"/mcp", "/dashboard", "/health"} {
		for _, host := range []string{"evil.example:8787", "evil.example", "localhost:9999", "127.0.0.1", ""} {
			if got := hostGuardStatus(t, h, path, host); got != http.StatusForbidden {
				t.Errorf("%s with Host %q = %d, want 403", path, host, got)
			}
		}
	}
}

func TestHostGuardAcceptsLoopbackOnBoundPort(t *testing.T) {
	h := NewHTTPServerWithOptions(HTTPServerOptions{Port: 8787, Token: "secret"})
	for _, host := range []string{"localhost:8787", "LOCALHOST:8787", "127.0.0.1:8787", "[::1]:8787"} {
		// No bearer token: the request must reach auth and get 401, not 403.
		if got := hostGuardStatus(t, h, "/mcp", host); got != http.StatusUnauthorized {
			t.Errorf("Host %q = %d, want 401 (reached auth)", host, got)
		}
		if got := hostGuardStatus(t, h, "/health", host); got != http.StatusOK {
			t.Errorf("/health Host %q = %d, want 200", host, got)
		}
	}
}

func TestHostGuardPortlessHostMeansPort80(t *testing.T) {
	h80 := NewHTTPServerWithOptions(HTTPServerOptions{Port: 80, Token: "secret"})
	if got := hostGuardStatus(t, h80, "/health", "localhost"); got != http.StatusOK {
		t.Errorf("portless Host on port 80 = %d, want 200", got)
	}
	h := NewHTTPServerWithOptions(HTTPServerOptions{Port: 8787, Token: "secret"})
	if got := hostGuardStatus(t, h, "/health", "localhost"); got != http.StatusForbidden {
		t.Errorf("portless Host on port 8787 = %d, want 403", got)
	}
}

func TestHostGuardAcceptsConfiguredHostAndPublicURL(t *testing.T) {
	h := NewHTTPServerWithOptions(HTTPServerOptions{
		Host:                  "0.0.0.0",
		Port:                  8787,
		OAuthIntrospectionURL: "https://auth.example/introspect",
		PublicURL:             "https://trvl.example.com",
	})
	for _, host := range []string{"trvl.example.com", "trvl.example.com:443", "TRVL.example.com"} {
		if got := hostGuardStatus(t, h, "/health", host); got != http.StatusOK {
			t.Errorf("public host %q = %d, want 200", host, got)
		}
	}
	if got := hostGuardStatus(t, h, "/health", "trvl.example.com:8443"); got != http.StatusForbidden {
		t.Errorf("public host on a foreign port = %d, want 403", got)
	}
	if got := hostGuardStatus(t, h, "/health", "localhost:8787"); got != http.StatusOK {
		t.Errorf("loopback with OAuth remote bind = %d, want 200", got)
	}
	if got := hostGuardStatus(t, h, "/health", "evil.example"); got != http.StatusForbidden {
		t.Errorf("foreign host with OAuth remote bind = %d, want 403", got)
	}

	named := NewHTTPServerWithOptions(HTTPServerOptions{Host: "trvl.lan", Port: 8787, Token: "x"})
	if got := hostGuardStatus(t, named, "/health", "trvl.lan:8787"); got != http.StatusOK {
		t.Errorf("configured --host = %d, want 200", got)
	}
}

func TestHostGuardWildcardBindAcceptsOwnAddressOnly(t *testing.T) {
	h := NewHTTPServerWithOptions(HTTPServerOptions{Host: "0.0.0.0", Port: 8787, Token: "secret"})
	own := net.ParseIP("192.168.1.20")
	if got := hostGuardStatusFrom(t, h, "/health", "192.168.1.20:8787", own); got != http.StatusOK {
		t.Errorf("direct IP equal to local address = %d, want 200", got)
	}
	if got := hostGuardStatusFrom(t, h, "/health", "192.168.1.99:8787", own); got != http.StatusForbidden {
		t.Errorf("direct IP not the local address = %d, want 403", got)
	}
	if got := hostGuardStatusFrom(t, h, "/health", "evil.example:8787", own); got != http.StatusForbidden {
		t.Errorf("DNS name on wildcard bind without public URL = %d, want 403", got)
	}
	if got := hostGuardStatus(t, h, "/health", "192.168.1.20:8787"); got != http.StatusForbidden {
		t.Errorf("direct IP with no local address known = %d, want 403", got)
	}
	for _, host := range []string{"0.0.0.0:8787", "[::]:8787"} {
		if got := hostGuardStatusFrom(t, h, "/health", host, net.ParseIP("0.0.0.0")); got != http.StatusForbidden {
			t.Errorf("unspecified Host %q = %d, want 403", host, got)
		}
	}
	if got := hostGuardStatusFrom(t, h, "/health", "192.168.1.20:9999", own); got != http.StatusForbidden {
		t.Errorf("local-address IP on a foreign port = %d, want 403", got)
	}
}

func TestHostGuardPublicURLWithCustomPort(t *testing.T) {
	h := NewHTTPServerWithOptions(HTTPServerOptions{Port: 8787, Token: "x", PublicURL: "https://trvl.example.com:8443"})
	if got := hostGuardStatus(t, h, "/health", "trvl.example.com:8443"); got != http.StatusOK {
		t.Errorf("public host with its port = %d, want 200", got)
	}
	if got := hostGuardStatus(t, h, "/health", "trvl.example.com"); got != http.StatusForbidden {
		t.Errorf("portless public host when URL names port 8443 = %d, want 403", got)
	}
}

func TestValidatePublicURL(t *testing.T) {
	for _, ok := range []string{"", "  ", "https://trvl.example.com", "http://localhost:8787/mcp"} {
		if err := validatePublicURL(ok); err != nil {
			t.Errorf("validatePublicURL(%q) = %v, want nil", ok, err)
		}
	}
	for _, bad := range []string{"trvl.example.com", "https://", "ftp://x.example", "://bad", "/mcp"} {
		if err := validatePublicURL(bad); err == nil {
			t.Errorf("validatePublicURL(%q) = nil, want error", bad)
		}
	}
}

func TestHostGuardOriginOnMCP(t *testing.T) {
	h := NewHTTPServerWithOptions(HTTPServerOptions{
		Port:                  8787,
		OAuthIntrospectionURL: "https://auth.example/introspect",
		PublicURL:             "https://trvl.example.com",
	})
	cases := []struct {
		name    string
		origins []string
		want    int
	}{
		{"absent", nil, http.StatusUnauthorized},
		{"localhost", []string{"http://localhost:3000"}, http.StatusUnauthorized},
		{"public", []string{"https://trvl.example.com"}, http.StatusUnauthorized},
		{"public explicit default port", []string{"https://trvl.example.com:443"}, http.StatusUnauthorized},
		{"public wrong scheme", []string{"http://trvl.example.com"}, http.StatusForbidden},
		{"public wrong port", []string{"https://trvl.example.com:8443"}, http.StatusForbidden},
		{"foreign", []string{"https://evil.example"}, http.StatusForbidden},
		{"null", []string{"null"}, http.StatusForbidden},
		{"empty value", []string{""}, http.StatusForbidden},
		{"two values", []string{"http://localhost:3000", "https://evil.example"}, http.StatusForbidden},
	}
	for _, c := range cases {
		if got := hostGuardStatus(t, h, "/mcp", "localhost:8787", c.origins...); got != c.want {
			t.Errorf("%s: Origin %q = %d, want %d", c.name, c.origins, got, c.want)
		}
	}
	// Origin is only enforced on /mcp.
	if got := hostGuardStatus(t, h, "/health", "localhost:8787", "https://evil.example"); got != http.StatusOK {
		t.Errorf("/health with foreign Origin = %d, want 200", got)
	}
}

// Go answers a server-wide "OPTIONS *" itself unless the server config turns
// that off; the real server config must send it through the guard.
func TestHostGuardCoversServerWideOptions(t *testing.T) {
	h := NewHTTPServerWithOptions(HTTPServerOptions{Port: 8787, Token: "secret"})
	ts := httptest.NewUnstartedServer(nil)
	ts.Config = h.newServer("")
	ts.Start()
	defer ts.Close()

	conn, err := net.Dial("tcp", ts.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()
	if _, err := conn.Write([]byte("OPTIONS * HTTP/1.1\r\nHost: evil.example\r\nConnection: close\r\n\r\n")); err != nil {
		t.Fatal(err)
	}
	resp, err := http.ReadResponse(bufio.NewReader(conn), nil)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Errorf("OPTIONS * with foreign Host = %d, want 403", resp.StatusCode)
	}
}
