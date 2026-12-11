package mcp

import (
	"context"
	"errors"
	"net"
	"testing"
)

// G9: the usage tick starts only once the HTTP listener is bound; a server
// that cannot bind never starts it.
func TestRED_HTTPUsageNotStartedWhenTheBindFails(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ln.Close() }()
	port := ln.Addr().(*net.TCPAddr).Port

	started := false
	orig := startUsageFn
	startUsageFn = func(context.Context, *Server) { started = true }
	t.Cleanup(func() { startUsageFn = orig })

	err = RunHTTPWithOptions(HTTPServerOptions{Host: "127.0.0.1", Port: port, Token: "red-test-token"})
	var opErr *net.OpError
	if !errors.As(err, &opErr) || opErr.Op != "listen" {
		t.Fatalf("RunHTTPWithOptions on an occupied port = %v, want a listen (bind) error", err)
	}
	if started {
		t.Fatalf("usage started although the bind failed: %v", err)
	}
}
