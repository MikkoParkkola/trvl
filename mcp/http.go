package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"path"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"golang.org/x/net/idna"
)

const defaultHTTPHost = "127.0.0.1"

// authAudit holds aggregate counters for auth decisions surfaced on /health.
//
// Only aggregate counts are exposed (never subjects, tokens, or denial
// reasons) because /health is unauthenticated. Counters are atomic so the
// shared HTTPServer is safe under concurrent requests.
type authAudit struct {
	allowed atomic.Uint64
	denied  atomic.Uint64
}

// HTTPServer wraps an MCP Server with an HTTP transport.
type HTTPServer struct {
	server *Server
	host   string
	port   int
	auth   *HTTPAuth
	audit  authAudit
	prm    *protectedResourceMetadata
	// publicURL is the configured externally visible URL (nil when unset);
	// its host and origin are accepted by hostGuard in addition to loopback.
	publicURL *url.URL
	// publicURLErr is a bad PublicURL; ListenAndServe refuses to start on it.
	publicURLErr error
}

// HTTPServerOptions configures the HTTP MCP transport.
type HTTPServerOptions struct {
	Host                  string
	Port                  int
	Token                 string
	ReadToken             string
	WriteToken            string
	OAuthIntrospectionURL string
	OAuthClientID         string
	OAuthClientSecret     string
	OAuthAudience         string
	OAuthIssuer           string
	PublicURL             string
	HTTPClient            *http.Client
}

// NewHTTPServer creates an HTTP transport for the MCP server on the given port.
func NewHTTPServer(port int) *HTTPServer {
	return NewHTTPServerWithOptions(HTTPServerOptions{Host: defaultHTTPHost, Port: port})
}

// NewHTTPServerWithOptions creates an HTTP transport for the MCP server.
func NewHTTPServerWithOptions(opts HTTPServerOptions) *HTTPServer {
	host := strings.TrimSpace(opts.Host)
	if host == "" {
		host = defaultHTTPHost
	}
	publicURL, publicURLErr := parsePublicURL(opts.PublicURL)
	return &HTTPServer{
		server:       NewServer(),
		host:         host,
		port:         opts.Port,
		auth:         NewHTTPAuth(opts),
		prm:          buildProtectedResourceMetadata(opts),
		publicURL:    publicURL,
		publicURLErr: publicURLErr,
	}
}

// hostGuard refuses DNS-rebinding requests before any handler or auth runs:
// the Host must be a loopback name or the configured host on the bound port
// (or the configured public URL), and on /mcp a present Origin must be
// localhost or the public URL's origin.
func (h *HTTPServer) hostGuard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !h.hostAllowed(r) || (path.Clean(r.URL.Path) == "/mcp" && !h.originAllowed(r.Header.Values("Origin"))) {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		// Go's own server-wide OPTIONS handler is off (it would answer before
		// this guard), so answer an allowed "OPTIONS *" here.
		if r.Method == http.MethodOptions && r.RequestURI == "*" {
			w.Header().Set("Content-Length", "0")
			w.WriteHeader(http.StatusOK)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// handler is the full request path ListenAndServe installs; tests use it too.
func (h *HTTPServer) handler() http.Handler { return h.hostGuard(h.newMux()) }

// parsePublicURL parses the configured public URL: empty means unset (nil);
// otherwise it must be an absolute http(s) URL with a named, non-wildcard host.
func parsePublicURL(raw string) (*url.URL, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, nil
	}
	u, err := url.Parse(raw)
	if err == nil && (u.Scheme == "http" || u.Scheme == "https") && canonHost(u.Hostname()) != "" {
		if a, perr := netip.ParseAddr(u.Hostname()); perr != nil || !a.IsUnspecified() {
			return u, nil
		}
	}
	return nil, fmt.Errorf("refusing to start: public URL %q must be an absolute http(s) URL with a host name or address that is not a wildcard", raw)
}

// canonHost returns a comparable form of a host name or IP literal: no
// trailing dot, IP literals in canonical text form, DNS names lower-cased and
// punycode-encoded (IDNA lookup profile).
func canonHost(host string) string {
	host = strings.TrimSuffix(host, ".")
	if a, err := netip.ParseAddr(host); err == nil {
		return a.Unmap().String()
	}
	if ascii, err := idna.Lookup.ToASCII(host); err == nil {
		return ascii
	}
	return strings.ToLower(host)
}

// canonPort parses a port, or returns the scheme's default when it is empty.
// Padded forms such as "0443" give the same number as "443".
func canonPort(port, scheme string) (uint16, bool) {
	if port == "" {
		if strings.EqualFold(scheme, "https") {
			return 443, true
		}
		return 80, true
	}
	n, err := strconv.ParseUint(port, 10, 16)
	return uint16(n), err == nil
}

// samePort reports whether two port strings name the same port under their schemes.
func samePort(a, aScheme, b, bScheme string) bool {
	pa, okA := canonPort(a, aScheme)
	pb, okB := canonPort(b, bScheme)
	return okA && okB && pa == pb
}

func (h *HTTPServer) hostAllowed(r *http.Request) bool {
	name, port, err := net.SplitHostPort(r.Host)
	if err != nil {
		name, port = strings.Trim(r.Host, "[]"), ""
	}
	name = canonHost(name)
	if h.publicURL != nil && name == canonHost(h.publicURL.Hostname()) &&
		samePort(port, h.publicURL.Scheme, h.publicURL.Port(), h.publicURL.Scheme) {
		return true
	}
	// Direct listener: compare with the port actually bound (it differs from
	// the configured one for port 0); an omitted port means 80.
	local, haveLocal := r.Context().Value(http.LocalAddrContextKey).(*net.TCPAddr)
	listenPort := strconv.Itoa(h.port)
	if haveLocal {
		listenPort = strconv.Itoa(local.Port)
	}
	if !samePort(port, "http", listenPort, "http") {
		return false
	}
	addr, ipErr := netip.ParseAddr(name)
	if ipErr == nil && addr.IsUnspecified() {
		return false // a wildcard bind address is never a valid Host
	}
	if isLoopbackHost(name) || name == canonHost(h.host) {
		return true
	}
	// Wildcard bind: an IP literal equal to the connection's local address is
	// the address the client really reached. DNS rebinding needs a name, so an
	// IP literal cannot be a rebound page.
	if ipErr == nil && haveLocal {
		if la, ok := netip.AddrFromSlice(local.IP); ok {
			return la.Unmap() == addr.Unmap()
		}
	}
	return false
}

// parseOrigin accepts only a serialized origin: scheme://host[:port] with no
// userinfo, path, query or fragment.
func parseOrigin(origin string) (*url.URL, bool) {
	u, err := url.Parse(origin)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" ||
		u.User != nil || u.Path != "" || u.RawPath != "" || u.RawQuery != "" || u.ForceQuery ||
		u.Fragment != "" || u.Opaque != "" {
		return nil, false
	}
	return u, true
}

// originAllowed takes every Origin header value: none is fine, otherwise
// exactly one non-empty, well-formed value that is localhost or the public
// URL's origin (scheme, host and port).
func (h *HTTPServer) originAllowed(values []string) bool {
	if len(values) == 0 {
		return true
	}
	if len(values) > 1 {
		return false
	}
	u, ok := parseOrigin(values[0])
	if !ok {
		return false
	}
	if isLoopbackHost(canonHost(u.Hostname())) {
		return true
	}
	return h.publicURL != nil && strings.EqualFold(u.Scheme, h.publicURL.Scheme) &&
		canonHost(u.Hostname()) == canonHost(h.publicURL.Hostname()) &&
		samePort(u.Port(), u.Scheme, h.publicURL.Port(), h.publicURL.Scheme)
}

// ListenAndServe starts the HTTP server. It blocks until the server exits.
//
// Coverage exclusion: blocking HTTP server entry point.
// The handler logic (handleMCP, handleHealth) is tested via httptest in server_extra_test.go.
func (h *HTTPServer) ListenAndServe() error {
	ln, addr, err := h.listen()
	if err != nil {
		return err
	}
	return h.serve(ln, addr)
}

// listen checks the public URL and token check, then binds, so a caller can start
// work that should only run once the server really serves.
func (h *HTTPServer) listen() (net.Listener, string, error) {
	if h.publicURLErr != nil {
		return nil, "", h.publicURLErr
	}
	if h.auth.oauthErr != nil {
		return nil, "", fmt.Errorf("refusing to start: %w", h.auth.oauthErr)
	}
	addr := net.JoinHostPort(h.host, strconv.Itoa(h.port))
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return nil, "", err
	}
	return ln, addr, nil
}

// serve runs the server on a bound listener until it stops; the http.Server
// owns ln from here and closes it on return.
func (h *HTTPServer) serve(ln net.Listener, addr string) error {
	log.Printf("trvl MCP server listening on http://%s/mcp", ln.Addr())
	return h.newServer(addr).Serve(ln)
}

// newServer builds the http.Server ListenAndServe runs; tests reuse it so they
// exercise the real configuration. DisableGeneralOptionsHandler routes
// server-wide "OPTIONS *" through the guard too.
func (h *HTTPServer) newServer(addr string) *http.Server {
	return &http.Server{
		Addr:                         addr,
		Handler:                      h.handler(),
		ReadTimeout:                  30 * time.Second,
		WriteTimeout:                 60 * time.Second,
		IdleTimeout:                  120 * time.Second,
		DisableGeneralOptionsHandler: true,
	}
}

// newMux builds the route table. Split out from ListenAndServe so tests can
// exercise routing (well-known 404s in static-token-only mode) without
// binding a socket.
func (h *HTTPServer) newMux() *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("/mcp", h.handleMCP)
	mux.HandleFunc("/health", h.handleHealth)
	mux.HandleFunc("/dashboard", h.handleDashboard)
	if h.prm != nil {
		mux.HandleFunc(h.prm.rootPath, h.handleProtectedResourceMetadata)
		if h.prm.suffixedPath != h.prm.rootPath {
			mux.HandleFunc(h.prm.suffixedPath, h.handleProtectedResourceMetadata)
		}
	}
	return mux
}

// handleProtectedResourceMetadata serves the RFC 9728 PRM document. Both
// well-known routes are unregistered (404) unless OAuth introspection, an
// issuer, and a valid public URL are all configured (design doc (c)).
func (h *HTTPServer) handleProtectedResourceMetadata(w http.ResponseWriter, r *http.Request) {
	if h.prm == nil {
		http.NotFound(w, r)
		return
	}
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(h.prm.doc)
}

func (h *HTTPServer) handleMCP(w http.ResponseWriter, r *http.Request) {
	// CORS headers — restrict to localhost origins only.
	origin := r.Header.Get("Origin")
	if isLocalhostOrigin(origin) {
		w.Header().Set("Access-Control-Allow-Origin", origin)
	}
	w.Header().Set("Access-Control-Allow-Methods", "POST, OPTIONS")
	w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type, Mcp-Method, Mcp-Name, MCP-Protocol-Version")

	if r.Method == http.MethodOptions {
		w.WriteHeader(http.StatusNoContent)
		return
	}

	// Limit request body to 1MB to prevent abuse. Read before the auth check
	// so a 401 can pick the right WWW-Authenticate challenge scope from the
	// tool being called (design doc (d)); a read failure still 401s below,
	// and is reported as a body error only once the request is authorized.
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	body, bodyErr := io.ReadAll(r.Body)
	defer func() { _ = r.Body.Close() }()

	access, ok := h.authorize(r)
	if !ok {
		h.audit.denied.Add(1)
		slogHTTPAuthDecision("deny", "", "", "missing or invalid bearer token")
		if challenge := h.wwwAuthenticateChallenge(body); challenge != "" {
			w.Header().Set("WWW-Authenticate", challenge)
		}
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}

	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	if bodyErr != nil {
		http.Error(w, "failed to read body", http.StatusBadRequest)
		return
	}

	var req Request
	if err := json.Unmarshal(body, &req); err != nil {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		resp := Response{
			JSONRPC: "2.0",
			Error:   &Error{Code: -32700, Message: fmt.Sprintf("parse error: %v", err)},
		}
		_ = json.NewEncoder(w).Encode(resp)
		return
	}

	if errResp, requiredScope := h.authorizeJSONRPC(&req, access); errResp != nil {
		h.audit.denied.Add(1)
		slogHTTPAuthDecision("deny", req.Method, scopeSummary(access), errResp.Message)
		w.Header().Set("WWW-Authenticate", h.insufficientScopeChallenge(requiredScope))
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusForbidden)
		_ = json.NewEncoder(w).Encode(Response{
			JSONRPC: "2.0",
			ID:      req.ID,
			Error:   errResp,
		})
		return
	}

	h.audit.allowed.Add(1)
	slogHTTPAuthDecision("allow", req.Method, scopeSummary(access), access.Subject)
	// A subject arriving in the body is never trusted: the one the token earned
	// replaces whatever the decoder left (it cannot, the field is unexported).
	req.subject = ownerOfAccess(access)

	if errResp := headerContractError(r.Header.Get("MCP-Protocol-Version"), r.Header.Get("Mcp-Method"), r.Header.Get("Mcp-Name"), &req); errResp != nil {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(Response{JSONRPC: "2.0", ID: req.ID, Error: errResp})
		return
	}

	if req.Method == "subscriptions/listen" {
		h.streamListen(w, r, &req)
		return
	}

	resp := h.server.HandleRequest(&req)
	if resp == nil {
		// Notification — return 204 No Content.
		w.WriteHeader(http.StatusNoContent)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(resp)
}

// streamListen is the HTTP form of subscriptions/listen: the ack is the first
// SSE event, updates for opted-in resource URIs follow, and the JSON-RPC
// result is written when the client disconnects.
func (h *HTTPServer) streamListen(w http.ResponseWriter, r *http.Request, req *Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unsupported", http.StatusInternalServerError)
		return
	}
	rc := http.NewResponseController(w)
	_ = rc.SetWriteDeadline(time.Time{})

	sub, ack, rpcErr := h.server.openListen(req, func(method string, params any) {
		writeSSE(w, map[string]any{"jsonrpc": "2.0", "method": method, "params": params})
		flusher.Flush()
	})
	if rpcErr != nil {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_ = json.NewEncoder(w).Encode(Response{JSONRPC: "2.0", ID: req.ID, Error: rpcErr})
		return
	}

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("X-Accel-Buffering", "no")
	writeSSE(w, map[string]any{
		"jsonrpc": "2.0",
		"method":  "notifications/subscriptions/acknowledged",
		"params":  ack,
	})
	flusher.Flush()
	h.server.markListenReady(sub)

	<-r.Context().Done()
	resp := h.server.finish(req, h.server.closeListen(sub))
	if resp != nil {
		writeSSE(w, resp)
		flusher.Flush()
	}
}

func writeSSE(w http.ResponseWriter, v any) {
	data, err := json.Marshal(v)
	if err != nil {
		return
	}
	_, _ = fmt.Fprintf(w, "data: %s\n\n", data)
}

// challengeScope picks the WWW-Authenticate scope for an unauthenticated
// request (design doc (d)): trvl:write only for a tools/call naming a tool
// toolRequiresWrite reports as write; trvl:read for everything else,
// including no body, an unparseable body, or a non-tools/call method.
func (h *HTTPServer) challengeScope(body []byte) string {
	if len(body) == 0 {
		return scopeRead
	}
	var req Request
	if err := json.Unmarshal(body, &req); err != nil || req.Method != "tools/call" {
		return scopeRead
	}
	if _, requiresWrite, ok := h.server.toolWriteRequirement(&req); ok && requiresWrite {
		return scopeWrite
	}
	return scopeRead
}

// wwwAuthenticateChallenge returns the 401 challenge header value, or "" when
// PRM is disabled (static-token-only mode has no authorization server to
// point a client at — design doc (c)).
func (h *HTTPServer) wwwAuthenticateChallenge(body []byte) string {
	if h.prm == nil {
		return ""
	}
	return fmt.Sprintf(`Bearer resource_metadata="%s", scope=%q`, h.prm.challengeURL, h.challengeScope(body))
}

// insufficientScopeChallenge returns the 403 WWW-Authenticate value for an
// authenticated request whose token lacks requiredScope (RFC 6750 §3.1). It
// omits resource_metadata in static-token-only mode (design doc (c) — no
// authorization server to point a client at there).
func (h *HTTPServer) insufficientScopeChallenge(requiredScope string) string {
	if h.prm == nil {
		return fmt.Sprintf(`Bearer error="insufficient_scope", scope=%q`, requiredScope)
	}
	return fmt.Sprintf(`Bearer resource_metadata="%s", error="insufficient_scope", scope=%q`, h.prm.challengeURL, requiredScope)
}

func (h *HTTPServer) authorize(r *http.Request) (RequestAccess, bool) {
	if h.auth == nil || !h.auth.Configured() {
		return FullAccess("anonymous", "disabled"), true
	}
	auth := strings.TrimSpace(r.Header.Get("Authorization"))
	const prefix = "Bearer "
	if !strings.HasPrefix(auth, prefix) {
		return RequestAccess{}, false
	}
	return h.auth.Authenticate(r.Context(), strings.TrimSpace(strings.TrimPrefix(auth, prefix)))
}

func (h *HTTPServer) authorizeJSONRPC(req *Request, access RequestAccess) (*Error, string) {
	if !access.CanRead() {
		return &Error{Code: -32001, Message: "permission denied: token requires trvl:read scope"}, scopeRead
	}
	if req.Method != "tools/call" {
		return nil, ""
	}
	tool, requiresWrite, ok := h.server.toolWriteRequirement(req)
	if !ok {
		return nil, ""
	}
	if requiresWrite && !access.CanWrite() {
		return &Error{Code: -32001, Message: fmt.Sprintf("permission denied: tool %s requires trvl:write scope", tool)}, scopeWrite
	}
	return nil, ""
}

func (h *HTTPServer) handleHealth(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	// /health is unauthenticated: expose only aggregate auth-decision counts,
	// never subjects, tokens, scopes, or denial reasons.
	_ = json.NewEncoder(w).Encode(map[string]interface{}{
		"status":  "ok",
		"server":  serverName,
		"version": serverVersion,
		"tools":   len(h.server.tools),
		"auth": map[string]interface{}{
			"enforced":          h.auth != nil && h.auth.Configured(),
			"decisions_allowed": h.audit.allowed.Load(),
			"decisions_denied":  h.audit.denied.Load(),
		},
	})
}

// isLocalhostOrigin checks if the origin is a localhost URL (any port).
func isLocalhostOrigin(origin string) bool {
	if origin == "" {
		return false
	}
	u, err := url.Parse(origin)
	if err != nil {
		return false
	}
	return isLoopbackHost(u.Hostname())
}

// isLoopbackHost reports whether host is "localhost" (a trailing dot is the
// same name) or a loopback IP literal.
func isLoopbackHost(host string) bool {
	if strings.EqualFold(strings.TrimSuffix(host, "."), "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// isRemoteBindHost reports whether binding to host exposes the server beyond
// the loopback interface. Empty/loopback hosts are local; "0.0.0.0", "::", any
// public IP, or a non-localhost hostname are treated as remote.
func isRemoteBindHost(host string) bool {
	h := strings.TrimSpace(host)
	if h == "" {
		// Empty defaults to the loopback host (see NewHTTPServerWithOptions).
		return false
	}
	if isLoopbackHost(h) {
		return false
	}
	// Unspecified (0.0.0.0, ::) binds all interfaces, and any other IP or
	// hostname is not loopback: all remote.
	return true
}

// requireRemoteAuth enforces GH-89.AUTH.4: a remote (non-loopback) bind must
// have authentication explicitly configured. authConfigured reports whether a
// token or OAuth introspection URL was supplied. It returns a clear error when
// a remote bind would otherwise run unauthenticated.
func requireRemoteAuth(host string, authConfigured bool) error {
	if authConfigured || !isRemoteBindHost(host) {
		return nil
	}
	return fmt.Errorf(
		"refusing to start: --host %q exposes the MCP server beyond localhost but no authentication is configured; "+
			"set --token/--read-token/--write-token (or TRVL_MCP_TOKEN), or --oauth-introspection-url, before binding to a non-loopback host",
		strings.TrimSpace(host),
	)
}

func httpAuthConfigured(opts HTTPServerOptions) bool {
	return strings.TrimSpace(opts.Token) != "" ||
		strings.TrimSpace(opts.ReadToken) != "" ||
		strings.TrimSpace(opts.WriteToken) != "" ||
		strings.TrimSpace(opts.OAuthIntrospectionURL) != ""
}

func requireHTTPAuth(host string, authConfigured bool) error {
	if authConfigured {
		return nil
	}
	if isRemoteBindHost(host) {
		return requireRemoteAuth(host, false)
	}
	return fmt.Errorf(
		"refusing to start: --http requires explicit authentication; " +
			"set --token/--read-token/--write-token (or TRVL_MCP_TOKEN), or --oauth-introspection-url",
	)
}

// scopeSummary renders an access scope set for audit logging (never the token).
func scopeSummary(access RequestAccess) string {
	switch {
	case access.CanWrite():
		return "read+write"
	case access.CanRead():
		return "read"
	default:
		return "none"
	}
}

// RunHTTP starts the MCP server in HTTP mode on the given host and port.
//
// Coverage exclusion: blocking HTTP server entry point.
// Calls ListenAndServe, whose handler logic is tested via httptest in server_extra_test.go.
func RunHTTP(host string, port int, token string) error {
	return RunHTTPWithOptions(HTTPServerOptions{Host: host, Port: port, Token: token})
}

func RunHTTPWithOptions(opts HTTPServerOptions) error {
	if strings.TrimSpace(opts.Token) == "" {
		opts.Token = strings.TrimSpace(os.Getenv("TRVL_MCP_TOKEN"))
	}
	if strings.TrimSpace(opts.ReadToken) == "" {
		opts.ReadToken = strings.TrimSpace(os.Getenv("TRVL_MCP_READ_TOKEN"))
	}
	if strings.TrimSpace(opts.WriteToken) == "" {
		opts.WriteToken = strings.TrimSpace(os.Getenv("TRVL_MCP_WRITE_TOKEN"))
	}
	if strings.TrimSpace(opts.OAuthIntrospectionURL) == "" {
		opts.OAuthIntrospectionURL = strings.TrimSpace(os.Getenv("TRVL_MCP_OAUTH_INTROSPECTION_URL"))
	}
	if strings.TrimSpace(opts.OAuthClientID) == "" {
		opts.OAuthClientID = strings.TrimSpace(os.Getenv("TRVL_MCP_OAUTH_CLIENT_ID"))
	}
	if strings.TrimSpace(opts.OAuthClientSecret) == "" {
		opts.OAuthClientSecret = strings.TrimSpace(os.Getenv("TRVL_MCP_OAUTH_CLIENT_SECRET"))
	}
	if strings.TrimSpace(opts.OAuthAudience) == "" {
		opts.OAuthAudience = strings.TrimSpace(os.Getenv("TRVL_MCP_OAUTH_AUDIENCE"))
	}
	if strings.TrimSpace(opts.OAuthIssuer) == "" {
		opts.OAuthIssuer = strings.TrimSpace(os.Getenv("TRVL_MCP_OAUTH_ISSUER"))
	}
	if strings.TrimSpace(opts.PublicURL) == "" {
		opts.PublicURL = strings.TrimSpace(os.Getenv("TRVL_MCP_PUBLIC_URL"))
	}
	if err := requireHTTPAuth(opts.Host, httpAuthConfigured(opts)); err != nil {
		return err
	}
	if err := requireOAuthPRMConfig(opts); err != nil {
		return err
	}
	if strings.TrimSpace(opts.OAuthIntrospectionURL) != "" {
		log.Printf("trvl MCP HTTP OAuth introspection auth enabled")
	} else {
		log.Printf("trvl MCP HTTP auth enabled")
	}
	h := NewHTTPServerWithOptions(opts)
	ln, addr, err := h.listen()
	if err != nil {
		return err
	}
	// The daily usage upload starts only once the listener is bound, and ends
	// when serving ends.
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	startUsageFn(ctx, h.server)
	return h.serve(ln, addr)
}
