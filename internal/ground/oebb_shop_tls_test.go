package ground

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/providers"
)

// The shop refuses Go's TLS handshake, so no shop call may go through the
// plain client (live probe TestLiveProbe_OebbShopClientSignature, #959).
func init() {
	// Existing tests stand in for the shop through oebbClient.
	oebbShopTier1 = nil
}

type oebbStubFetcher struct {
	uas  []string
	body string
}

func (f *oebbStubFetcher) Do(req *http.Request) (*http.Response, error) {
	f.uas = append(f.uas, req.Header.Get("User-Agent"))
	return &http.Response{
		StatusCode: http.StatusOK,
		Header:     http.Header{},
		Body:       io.NopCloser(strings.NewReader(f.body)),
		Request:    req,
	}, nil
}

func (f *oebbStubFetcher) Get(string) (*http.Response, error) { return nil, errors.New("unused") }

type oebbForbiddenTransport struct{ t *testing.T }

func (r oebbForbiddenTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	r.t.Errorf("shop call %s went through the plain Go client", req.URL.Path)
	return nil, errors.New("plain client used")
}

func TestOebbShopCallsUseBrowserTLSClient(t *testing.T) {
	origClient, origTier1 := oebbClient, oebbShopTier1
	t.Cleanup(func() { oebbClient, oebbShopTier1, oebbShopFetcher = origClient, origTier1, nil })
	oebbShopFetcher = nil
	oebbClient = &http.Client{Transport: oebbForbiddenTransport{t}}
	stub := &oebbStubFetcher{body: `{"access_token":"tok"}`}
	oebbShopTier1 = func() (providers.Fetcher, error) { return stub, nil }

	token, err := oebbShopGetToken(context.Background())
	if err != nil || token != "tok" {
		t.Fatalf("oebbShopGetToken = %q, %v; want tok, nil", token, err)
	}
	if err := oebbShopInitUserData(context.Background(), token); err != nil {
		t.Fatalf("oebbShopInitUserData: %v", err)
	}
	if len(stub.uas) != 2 {
		t.Fatalf("browser client carried %d shop calls, want 2", len(stub.uas))
	}
	for _, ua := range stub.uas {
		if ua != oebbBrowserUA {
			t.Errorf("User-Agent = %q, want the browser one", ua)
		}
	}
}
