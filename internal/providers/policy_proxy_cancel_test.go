package providers

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/url"
	"testing"
)

// A lookup cancelled at browser teardown refused nothing, so the policy proxy
// must not record it as a refusal; a destination the policy blocks still is
// recorded (#740).
func TestPolicyProxyCancelledLookupIsNotARefusal(t *testing.T) {
	t.Setenv(AllowLocalEnv, "")
	lookup := func(context.Context, string) ([]net.IP, error) {
		return []net.IP{net.ParseIP("10.0.0.1")}, nil
	}
	policyProxy, err := startBrowserPolicyProxy(lookup, func(context.Context, string, string) (net.Conn, error) {
		return nil, errors.New("dial not expected")
	})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = policyProxy.Close() }()

	proxyURL, _ := url.Parse("http://" + policyProxy.Address())
	client := &http.Client{Transport: &http.Transport{Proxy: http.ProxyURL(proxyURL)}}

	// The lookup the proxy runs for a request whose browser is torn down: its
	// context is cancelled and the resolver reports the cancellation.
	cctx, ccancel := context.WithCancel(context.Background())
	ccancel()
	_, _, perr := pinHTTPURL(cctx, &url.URL{Scheme: "https", Host: "teardown.example"}, func(ctx context.Context, h string) ([]net.IP, error) {
		<-ctx.Done()
		return nil, &net.DNSError{Err: "operation was canceled", Name: h}
	})
	if perr == nil || errors.Is(perr, ErrDestinationRefused) || !errors.Is(perr, context.Canceled) {
		t.Fatalf("cancelled lookup error = %v, want context.Canceled and not ErrDestinationRefused", perr)
	}
	policyProxy.recordRefusal("teardown.example", perr)

	resp, err := client.Get("http://blocked.example/")
	if err == nil {
		_ = resp.Body.Close()
	}
	refusals := policyProxy.Refusals()
	if len(refusals) != 1 || refusals[0].Host != "blocked.example" || !errors.Is(refusals[0].Err, ErrDestinationRefused) {
		t.Fatalf("refusals = %+v, want only blocked.example as a policy refusal", refusals)
	}
}
