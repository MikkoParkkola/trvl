package mcp

import (
	"context"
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
	if err == nil {
		t.Fatal("RunHTTPWithOptions on an occupied port returned nil")
	}
	if started {
		t.Fatalf("usage started although the bind failed: %v", err)
	}
}
