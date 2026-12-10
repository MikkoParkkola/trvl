package mcp

import (
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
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
	var publicURL *url.URL
	if u, err := url.Parse(strings.TrimSpace(opts.PublicURL)); err == nil && u.Host != "" {
		publicURL = u
	}
	return &HTTPServer{
		server:    NewServer(),
		host:      host,
		port:      opts.Port,
		auth:      NewHTTPAuth(opts),
		prm:       buildProtectedResourceMetadata(opts),
		publicURL: publicURL,
	}
}

// hostGuard refuses DNS-rebinding requests before any handler or auth runs:
// the Host must be a loopback name or the configured host on the bound port
// (or the configured public URL), and on /mcp a present Origin must be
// localhost or the public URL's origin.
func (h *HTTPServer) hostGuard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !h.hostAllowed(r) || (r.URL.Path == "/mcp" && !h.originAllowed(r.Header.Values("Origin"))) {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// handler is the full request path ListenAndServe installs; tests use it too.
func (h *HTTPServer) handler() http.Handler { return h.hostGuard(h.newMux()) }

// portOrDefault returns port, or the scheme's default port when it is omitted.
func portOrDefault(port, scheme string) string {
	switch {
	case port != "":
		return port
	case strings.EqualFold(scheme, "https"):
		return "443"
	default:
		return "80"
	}
}

func (h *HTTPServer) hostAllowed(r *http.Request) bool {
	name, port, err := net.SplitHostPort(r.Host)
	if err != nil {
		name, port = strings.Trim(r.Host, "[]"), ""
	}
	if h.publicURL != nil && strings.EqualFold(name, h.publicURL.Hostname()) &&
		portOrDefault(port, h.publicURL.Scheme) == portOrDefault(h.publicURL.Port(), h.publicURL.Scheme) {
		return true
	}
	// Direct listener: an omitted port means 80.
	if portOrDefault(port, "http") != strconv.Itoa(h.port) {
		return false
	}
	ip := net.ParseIP(name)
	if ip != nil && ip.IsUnspecified() {
		return false // a wildcard bind address is never a valid Host
	}
	if isLoopbackHost(name) || strings.EqualFold(name, h.host) {
		return true
	}
	// Wildcard bind: an IP literal equal to the connection's local address is
	// the address the client really reached. DNS rebinding needs a name, so an
	// IP literal cannot be a rebound page.
	if ip != nil {
		if la, ok := r.Context().Value(http.LocalAddrContextKey).(*net.TCPAddr); ok {
			return la.IP.Equal(ip)
		}
	}
	return false
}

// originAllowed takes every Origin header value: none is fine, otherwise
// exactly one non-empty value that is localhost or the public URL's origin.
func (h *HTTPServer) originAllowed(values []string) bool {
	if len(values) == 0 {
		return true
	}
	if len(values) > 1 || values[0] == "" {
		return false
	}
	if isLocalhostOrigin(values[0]) {
		return true
	}
	u, err := url.Parse(values[0])
	if err != nil || h.publicURL == nil || !strings.EqualFold(u.Scheme, h.publicURL.Scheme) {
		return false
	}
	return strings.EqualFold(u.Hostname(), h.publicURL.Hostname()) &&
		portOrDefault(u.Port(), u.Scheme) == portOrDefault(h.publicURL.Port(), h.publicURL.Scheme)
}

// ListenAndServe starts the HTTP server. It blocks until the server exits.
//
// Coverage exclusion: blocking HTTP server entry point.
// The handler logic (handleMCP, handleHealth) is tested via httptest in server_extra_test.go.
func (h *HTTPServer) ListenAndServe() error {
	addr := net.JoinHostPort(h.host, strconv.Itoa(h.port))
	log.Printf("trvl MCP server listening on http://%s/mcp", addr)
	return h.newServer(addr).ListenAndServe()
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

// isLoopbackHost reports whether host is "localhost" or a loopback IP literal.
func isLoopbackHost(host string) bool {
	if strings.EqualFold(host, "localhost") {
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
	if strings.EqualFold(h, "localhost") {
		return false
	}
	if ip := net.ParseIP(h); ip != nil {
		// Unspecified (0.0.0.0, ::) binds all interfaces — that is remote.
		return !ip.IsLoopback()
	}
	// A non-loopback hostname (e.g. a public DNS name) is remote.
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

// validatePublicURL rejects a non-empty public URL that is not an absolute
// http(s) URL with a host: the Host/Origin guard would otherwise silently
// treat it as unset.
func validatePublicURL(raw string) error {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return fmt.Errorf("refusing to start: public URL %q must be an absolute http(s) URL with a host", raw)
	}
	return nil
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
	if err := validatePublicURL(opts.PublicURL); err != nil {
		return err
	}
	if strings.TrimSpace(opts.OAuthIntrospectionURL) != "" {
		log.Printf("trvl MCP HTTP OAuth introspection auth enabled")
	} else {
		log.Printf("trvl MCP HTTP auth enabled")
	}
	return NewHTTPServerWithOptions(opts).ListenAndServe()
}
