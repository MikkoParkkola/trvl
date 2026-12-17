package ground

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/models"
	"github.com/MikkoParkkola/trvl/internal/providers"
)

// The shop refuses Go's TLS handshake, so no shop call may go through the
// plain client (live probe TestLiveProbe_OebbShopClientSignature, #959).
func init() {
	// Fixture tests stand in for the shop through oebbClient; the live probe
	// and the tests below set oebbShopTier1 themselves.
	oebbShopTier1 = nil
}

// oebbStubFetcher answers each shop endpoint with its own body and records
// the path and User-Agent of every request.
type oebbStubFetcher struct {
	mu    sync.Mutex
	paths []string
	uas   []string
}

func (f *oebbStubFetcher) Do(req *http.Request) (*http.Response, error) {
	f.mu.Lock()
	f.paths = append(f.paths, req.URL.Path)
	f.uas = append(f.uas, req.Header.Get("User-Agent"))
	f.mu.Unlock()
	body := "{}"
	switch req.URL.Path {
	case "/api/domain/v1/anonymousToken":
		body = `{"access_token":"tok"}`
	case "/api/hafas/v4/timetable":
		body = `{"connections":[]}`
	case "/api/offer/v1/prices":
		body = `{"offers":[]}`
	}
	return &http.Response{
		StatusCode: http.StatusOK,
		Header:     http.Header{},
		Body:       io.NopCloser(strings.NewReader(body)),
		Request:    req,
	}, nil
}

func (f *oebbStubFetcher) Get(string) (*http.Response, error) { return nil, errors.New("unused") }

type oebbForbiddenTransport struct{ t *testing.T }

func (r oebbForbiddenTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	r.t.Errorf("shop call %s went through the plain Go client", req.URL.Path)
	return nil, errors.New("plain client used")
}

// oebbForbidPlainClient makes any shop call through oebbClient fail the test
// and resets the shop client cache around the test.
func oebbForbidPlainClient(t *testing.T) {
	t.Helper()
	origClient, origTier1 := oebbClient, oebbShopTier1
	t.Cleanup(func() { oebbClient, oebbShopTier1, oebbShopFetcher = origClient, origTier1, nil })
	oebbShopFetcher = nil
	oebbClient = &http.Client{Transport: oebbForbiddenTransport{t}}
}

func TestOebbShopCallsUseBrowserTLSClient(t *testing.T) {
	oebbForbidPlainClient(t)
	stub := &oebbStubFetcher{}
	builds := 0
	oebbShopTier1 = func() (providers.Fetcher, error) { builds++; return stub, nil }

	ctx := context.Background()
	token, err := oebbShopGetToken(ctx)
	if err != nil || token != "tok" {
		t.Fatalf("oebbShopGetToken = %q, %v; want tok, nil", token, err)
	}
	if err := oebbShopInitUserData(ctx, token); err != nil {
		t.Fatalf("oebbShopInitUserData: %v", err)
	}
	st := oebbStation{Name: "Wien Hbf", Number: 1}
	if _, err := oebbShopSearchTimetable(ctx, token, st, st, "2027-01-15T08:00:00"); err != nil {
		t.Fatalf("oebbShopSearchTimetable: %v", err)
	}
	if _, err := oebbShopGetPrices(ctx, token, []string{"c1"}); err != nil {
		t.Fatalf("oebbShopGetPrices: %v", err)
	}

	want := []string{
		"/api/domain/v1/anonymousToken", "/api/domain/v1/initUserData",
		"/api/hafas/v4/timetable", "/api/offer/v1/prices",
	}
	if strings.Join(stub.paths, ",") != strings.Join(want, ",") {
		t.Errorf("browser client carried %v, want %v", stub.paths, want)
	}
	for _, ua := range stub.uas {
		if ua != oebbBrowserUA {
			t.Errorf("User-Agent = %q, want the browser one", ua)
		}
	}
	if builds != 1 {
		t.Errorf("browser client built %d times, want once so session cookies persist", builds)
	}
}

// A browser client that cannot be built must surface as an error: a silent
// retry over Go's TLS would bring back the shop's 403 with no clue why.
func TestOebbShopBuildFailureIsNotSilent(t *testing.T) {
	oebbForbidPlainClient(t)
	buildErr := errors.New("tls-client boom")
	oebbShopTier1 = func() (providers.Fetcher, error) { return nil, buildErr }

	_, err := oebbShopGetToken(context.Background())
	if !errors.Is(err, buildErr) {
		t.Fatalf("oebbShopGetToken err = %v, want it to wrap the build error", err)
	}
}

// When the browser client cannot be built, SearchOebb still serves the HAFAS
// departures, unpriced, and its notice keeps the cause without claiming the
// shop refused anything.
func TestSearchOebb_BrowserClientBuildFailureFallsBackToTimetable(t *testing.T) {
	mock := &oebbMock{shopToken: oebbShopRefuses, mgateFile: oebbTripFixture}
	mock.install(t)
	origTier1 := oebbShopTier1
	t.Cleanup(func() { oebbShopTier1, oebbShopFetcher = origTier1, nil })
	buildErr := errors.New("tls-client boom")
	oebbShopTier1, oebbShopFetcher = func() (providers.Fetcher, error) { return nil, buildErr }, nil

	routes, err := SearchOebb(context.Background(), "Prague", "Vienna", "2026-11-17", "EUR")
	if len(routes) == 0 {
		t.Fatal("no timetable routes after the browser client failed to build")
	}
	var notice *models.ProviderNotice
	if !errors.As(err, &notice) || !errors.Is(err, buildErr) {
		t.Fatalf("err = %v (%T), want a ProviderNotice wrapping the build error", err, err)
	}
	if want := "fares unavailable: browser client could not start"; notice.FixHint != want {
		t.Errorf("FixHint = %q, want %q", notice.FixHint, want)
	}
}

// When the browser client fails to build and the timetable fails too, the hint
// still names the local cause, not a shop refusal, and the error keeps both.
func TestSearchOebb_BrowserClientAndTimetableBothFail(t *testing.T) {
	mock := &oebbMock{shopToken: oebbShopRefuses} // no mgate fixture: HAFAS answers 404
	mock.install(t)
	origTier1 := oebbShopTier1
	t.Cleanup(func() { oebbShopTier1, oebbShopFetcher = origTier1, nil })
	buildErr := errors.New("tls-client boom")
	oebbShopTier1, oebbShopFetcher = func() (providers.Fetcher, error) { return nil, buildErr }, nil

	routes, err := SearchOebb(context.Background(), "Prague", "Vienna", "2026-11-17", "EUR")
	if len(routes) != 0 {
		t.Fatalf("got %d routes, want none", len(routes))
	}
	var notice *models.ProviderNotice
	if !errors.As(err, &notice) || !errors.Is(err, buildErr) || !strings.Contains(err.Error(), "timetable fallback") {
		t.Fatalf("err = %v, want a notice keeping the build error and the timetable failure", err)
	}
	if want := "fares unavailable: browser client could not start; timetable fallback failed: retry later"; notice.FixHint != want {
		t.Errorf("FixHint = %q, want %q", notice.FixHint, want)
	}
}
