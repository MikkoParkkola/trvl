package mcp

import (
	"bufio"
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"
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

func TestParsePublicURL(t *testing.T) {
	for _, ok := range []string{"", "  ", "https://trvl.example.com", "http://localhost:8787/mcp", "https://[2001:db8::1]:8443"} {
		if _, err := parsePublicURL(ok); err != nil {
			t.Errorf("parsePublicURL(%q) = %v, want nil", ok, err)
		}
	}
	for _, bad := range []string{"trvl.example.com", "https://", "ftp://x.example", "://bad", "/mcp", "https://0.0.0.0", "http://[::]:8787", "https://:8443", "https://.", "http://."} {
		if _, err := parsePublicURL(bad); err == nil {
			t.Errorf("parsePublicURL(%q) = nil, want error", bad)
		}
	}
}

// Both the exported constructor path and ListenAndServe share the one parser:
// a bad public URL stops startup before any listener opens.
func TestListenAndServeRefusesBadPublicURL(t *testing.T) {
	h := NewHTTPServerWithOptions(HTTPServerOptions{Port: 0, Token: "x", PublicURL: "https://0.0.0.0"})
	errc := make(chan error, 1)
	go func() { errc <- h.ListenAndServe() }()
	select {
	case err := <-errc:
		if err == nil || !strings.Contains(err.Error(), "public URL") {
			t.Errorf("ListenAndServe with a wildcard public URL = %v, want a public URL error", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("ListenAndServe started serving with a wildcard public URL")
	}
}

func TestHostGuardCanonicalForms(t *testing.T) {
	h := NewHTTPServerWithOptions(HTTPServerOptions{Port: 8787, Token: "x", PublicURL: "https://Trvl.Example.com."})
	allowed := []string{
		"localhost.:8787", "[0:0:0:0:0:0:0:1]:8787", "localhost:08787", "[::ffff:127.0.0.1]:8787",
		"trvl.example.com", "TRVL.example.com.:0443", "trvl.example.com:443",
	}
	for _, host := range allowed {
		if got := hostGuardStatus(t, h, "/health", host); got != http.StatusOK {
			t.Errorf("Host %q = %d, want 200", host, got)
		}
	}
	for _, host := range []string{"localhost:8787x", "localhost:+8787", "localhost:98787", "trvl.example.com:44a", "trvl.example.com:65536"} {
		if got := hostGuardStatus(t, h, "/health", host); got != http.StatusForbidden {
			t.Errorf("Host %q = %d, want 403", host, got)
		}
	}
}

func TestHostGuardOriginMustBeSerializedOrigin(t *testing.T) {
	h := NewHTTPServerWithOptions(HTTPServerOptions{Port: 8787, Token: "x", PublicURL: "https://trvl.example.com"})
	for _, o := range []string{"http://user@localhost:3000", "http://localhost:3000/", "http://localhost:3000/x", "http://localhost:3000?q=1", "http://localhost:3000#f", "https://trvl.example.com/path", "chrome-extension://abc"} {
		if got := hostGuardStatus(t, h, "/mcp", "localhost:8787", o); got != http.StatusForbidden {
			t.Errorf("Origin %q = %d, want 403", o, got)
		}
	}
	for _, o := range []string{"http://localhost.:3000", "http://[::1]:3000", "https://TRVL.example.com.:443"} {
		if got := hostGuardStatus(t, h, "/mcp", "localhost:8787", o); got != http.StatusUnauthorized {
			t.Errorf("Origin %q = %d, want 401 (reached auth)", o, got)
		}
	}
}

func TestHostGuardOriginRuleAppliesToCleanedPath(t *testing.T) {
	h := NewHTTPServerWithOptions(HTTPServerOptions{Port: 8787, Token: "x"})
	for _, p := range []string{"/mcp", "//mcp", "/mcp/", "/mcp/../mcp", "/./mcp"} {
		if got := hostGuardStatus(t, h, p, "localhost:8787", "https://evil.example"); got != http.StatusForbidden {
			t.Errorf("path %q with foreign Origin = %d, want 403", p, got)
		}
	}
}

func TestHostGuardInternationalisedNames(t *testing.T) {
	h := NewHTTPServerWithOptions(HTTPServerOptions{Port: 8787, Token: "x", PublicURL: "https://Bücher.example"})
	if got := hostGuardStatus(t, h, "/health", "xn--bcher-kva.example"); got != http.StatusOK {
		t.Errorf("punycode Host for a Unicode public URL = %d, want 200", got)
	}
	if got := hostGuardStatus(t, h, "/mcp", "localhost:8787", "https://xn--bcher-kva.example"); got != http.StatusUnauthorized {
		t.Errorf("punycode Origin = %d, want 401 (reached auth)", got)
	}
	if got := hostGuardStatus(t, h, "/health", "xn--other-kva.example"); got != http.StatusForbidden {
		t.Errorf("other punycode Host = %d, want 403", got)
	}
}

func TestHostGuardOriginHostIsCanonicalisedBeforeLoopbackCheck(t *testing.T) {
	h := NewHTTPServerWithOptions(HTTPServerOptions{Port: 8787, Token: "x"})
	for _, o := range []string{"http://LOCALHOST.:3000", "http://[::ffff:127.0.0.1]:3000", "http://[0:0:0:0:0:0:0:1]:3000"} {
		if got := hostGuardStatus(t, h, "/mcp", "localhost:8787", o); got != http.StatusUnauthorized {
			t.Errorf("Origin %q = %d, want 401 (reached auth)", o, got)
		}
	}
}

func TestIsRemoteBindHostSharesLoopbackRule(t *testing.T) {
	for host, want := range map[string]bool{
		"": false, "localhost": false, "localhost.": false, "127.0.0.1": false, "::1": false,
		"0.0.0.0": true, "::": true, "192.168.1.5": true, "trvl.example.com": true,
	} {
		if got := isRemoteBindHost(host); got != want {
			t.Errorf("isRemoteBindHost(%q) = %v, want %v", host, got, want)
		}
	}
}

// startGuardServer runs the real server configuration (newServer) on ln.
func startGuardServer(t *testing.T, h *HTTPServer, ln net.Listener) string {
	t.Helper()
	ts := httptest.NewUnstartedServer(nil)
	_ = ts.Listener.Close()
	ts.Listener = ln
	ts.Config = h.newServer("")
	ts.Start()
	t.Cleanup(ts.Close)
	return ln.Addr().String()
}

func getStatus(t *testing.T, dialAddr, host string) int {
	t.Helper()
	code, err := tryGetStatus(dialAddr, host, 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	return code
}

func tryGetStatus(dialAddr, host string, timeout time.Duration) (int, error) {
	req, err := http.NewRequest(http.MethodGet, "http://"+dialAddr+"/health", nil)
	if err != nil {
		return 0, err
	}
	req.Host = host
	resp, err := (&http.Client{Timeout: timeout}).Do(req)
	if err != nil {
		return 0, err
	}
	_ = resp.Body.Close()
	return resp.StatusCode, nil
}

func TestHostGuardUsesActualListenerPort(t *testing.T) {
	h := NewHTTPServerWithOptions(HTTPServerOptions{Port: 0, Token: "x"})
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Skip("no loopback listener:", err)
	}
	addr := startGuardServer(t, h, ln)
	if got := getStatus(t, addr, addr); got != http.StatusOK {
		t.Errorf("Host with the OS-assigned port = %d, want 200", got)
	}
	if got := getStatus(t, addr, "localhost:1"); got != http.StatusForbidden {
		t.Errorf("Host with another port = %d, want 403", got)
	}
}

func TestHostGuardWildcardListenerAcceptsReachedAddress(t *testing.T) {
	var ip net.IP
	addrs, _ := net.InterfaceAddrs()
	for _, a := range addrs {
		if n, ok := a.(*net.IPNet); ok && n.IP.To4() != nil && !n.IP.IsLoopback() && !n.IP.IsLinkLocalUnicast() {
			ip = n.IP
			break
		}
	}
	if ip == nil {
		t.Skip("no non-loopback IPv4 address on this machine")
	}
	ln, err := net.Listen("tcp", "0.0.0.0:0")
	if err != nil {
		t.Skip("no wildcard listener:", err)
	}
	h := NewHTTPServerWithOptions(HTTPServerOptions{Host: "0.0.0.0", Port: 0, Token: "x"})
	startGuardServer(t, h, ln)
	port := strconv.Itoa(ln.Addr().(*net.TCPAddr).Port)
	reached := net.JoinHostPort(ip.String(), port)
	// The wildcard listener must answer on loopback; if it does not, the guard
	// or the server is broken, not the environment.
	loop := net.JoinHostPort("127.0.0.1", port)
	if got := getStatus(t, loop, loop); got != http.StatusOK {
		t.Fatalf("wildcard listener on loopback = %d, want 200", got)
	}
	// The LAN address may not answer on some hosts (firewalls); probe it with a
	// real request and skip when it does not.
	if _, err := tryGetStatus(reached, reached, 2*time.Second); err != nil {
		t.Skip("local interface address does not answer HTTP on this host:", err)
	}
	if got := getStatus(t, reached, reached); got != http.StatusOK {
		t.Errorf("direct IP actually reached = %d, want 200", got)
	}
	if got := getStatus(t, reached, net.JoinHostPort("203.0.113.9", port)); got != http.StatusForbidden {
		t.Errorf("another IP literal = %d, want 403", got)
	}
	if got := getStatus(t, reached, net.JoinHostPort("0.0.0.0", port)); got != http.StatusForbidden {
		t.Errorf("0.0.0.0 Host = %d, want 403", got)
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
// that off; the real server config must send it through the guard, and an
// allowed authority must still get 200.
func TestHostGuardCoversServerWideOptions(t *testing.T) {
	h := NewHTTPServerWithOptions(HTTPServerOptions{Port: 0, Token: "secret"})
	ts := httptest.NewUnstartedServer(nil)
	ts.Config = h.newServer("")
	ts.Start()
	defer ts.Close()

	optionsStar := func(host string) int {
		conn, err := net.Dial("tcp", ts.Listener.Addr().String())
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = conn.Close() }()
		if _, err := conn.Write([]byte("OPTIONS * HTTP/1.1\r\nHost: " + host + "\r\nConnection: close\r\n\r\n")); err != nil {
			t.Fatal(err)
		}
		resp, err := http.ReadResponse(bufio.NewReader(conn), nil)
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
		return resp.StatusCode
	}
	if got := optionsStar("evil.example"); got != http.StatusForbidden {
		t.Errorf("OPTIONS * with foreign Host = %d, want 403", got)
	}
	if got := optionsStar(ts.Listener.Addr().String()); got != http.StatusOK {
		t.Errorf("OPTIONS * with allowed Host = %d, want 200", got)
	}
}
