package nominatim

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

const oneHit = `[{"lat":"59.91","lon":"10.75","display_name":"Oslo, Norway","address":{"country_code":"no","city":"Oslo"},"boundingbox":["59.8","60.0","10.6","10.9"]}]`

func useServer(t *testing.T, h http.HandlerFunc) {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	t.Setenv(EnvURL, srv.URL+"/search")
	t.Setenv("TRVL_ALLOW_LOCAL_PROVIDERS", "1")
}

func TestLookupReadsPlaceCountryNameAndBounds(t *testing.T) {
	useServer(t, func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(oneHit)) })
	p, err := Lookup(context.Background(), "lookup-fields-xyz")
	if err != nil || p.Lat != 59.91 || p.Lon != 10.75 || p.CountryCode != "NO" || p.DisplayName != "Oslo, Norway" || p.Address["city"] != "Oslo" {
		t.Fatalf("Lookup = %+v, %v", p, err)
	}
	if p.Bounds == nil || p.Bounds.South != 59.8 || p.Bounds.North != 60.0 || p.Bounds.West != 10.6 || p.Bounds.East != 10.9 {
		t.Fatalf("bounds = %+v", p.Bounds)
	}
}

func TestLookupKeepsCoordinatesWhenOptionalFieldsAreMissing(t *testing.T) {
	useServer(t, func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(`[{"lat":"1.5","lon":"2.5"}]`)) })
	p, err := Lookup(context.Background(), "lookup-trimmed-xyz")
	if err != nil || p.Lat != 1.5 || p.Lon != 2.5 || p.CountryCode != "" || p.Bounds != nil {
		t.Fatalf("Lookup = %+v, %v", p, err)
	}
}

func TestConcurrentLookupsOfOnePlaceMakeOneRequest(t *testing.T) {
	var n atomic.Int64
	useServer(t, func(w http.ResponseWriter, r *http.Request) {
		n.Add(1)
		time.Sleep(150 * time.Millisecond)
		_, _ = w.Write([]byte(oneHit))
	})
	var wg sync.WaitGroup
	for i, q := range []string{"Shared-Place-Xyz", " shared-place-xyz ", "SHARED-PLACE-XYZ"} {
		for j := 0; j < 7; j++ {
			wg.Add(1)
			go func(q string) {
				defer wg.Done()
				if _, err := Lookup(context.Background(), q); err != nil {
					t.Error(err)
				}
			}(q)
		}
		_ = i
	}
	wg.Wait()
	if got := n.Load(); got != 1 {
		t.Fatalf("21 callers over 3 spellings made %d requests, want 1", got)
	}
	if _, err := Lookup(context.Background(), "shared-place-xyz"); err != nil || n.Load() != 1 {
		t.Fatalf("a later call must hit the cache (requests=%d, err=%v)", n.Load(), err)
	}
}

func TestACallerThatLeavesDoesNotFailTheOthers(t *testing.T) {
	var n atomic.Int64
	arrived := make(chan struct{}, 4)
	release := make(chan struct{})
	var releaseOnce sync.Once
	free := func() { releaseOnce.Do(func() { close(release) }) }
	useServer(t, func(w http.ResponseWriter, r *http.Request) {
		n.Add(1)
		arrived <- struct{}{}
		<-release
		_, _ = w.Write([]byte(oneHit))
	})
	t.Cleanup(free) // registered after the server's close, so it runs first: the handler is never left blocked
	first, cancelFirst := context.WithCancel(context.Background())
	firstDone := make(chan error, 1)
	go func() { _, err := Lookup(first, "leaver-place-xyz"); firstDone <- err }()
	select {
	case <-arrived: // the first caller's request is at the server
	case <-time.After(10 * time.Second):
		t.Fatal("the first request never reached the server")
	}
	cancelFirst()
	select {
	case err := <-firstDone:
		if err == nil {
			t.Fatal("the caller that left must get its own error")
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the caller that left never returned")
	}
	second := make(chan error, 1)
	go func() { _, err := Lookup(context.Background(), "leaver-place-xyz"); second <- err }()
	time.Sleep(20 * time.Millisecond) // let the second caller join the pending request
	free()
	if err := <-second; err != nil {
		t.Fatalf("the other caller must still get the place: %v", err)
	}
	if n.Load() != 1 {
		t.Fatalf("requests = %d, want 1", n.Load())
	}
}

func TestFailedLookupsAreNotCached(t *testing.T) {
	var n atomic.Int64
	useServer(t, func(w http.ResponseWriter, r *http.Request) {
		if n.Add(1) == 1 {
			http.Error(w, "down", http.StatusInternalServerError)
			return
		}
		_, _ = w.Write([]byte(oneHit))
	})
	if _, err := Lookup(context.Background(), "retry-place-xyz"); err == nil {
		t.Fatal("first answer was a 500")
	}
	if _, err := Lookup(context.Background(), "retry-place-xyz"); err != nil {
		t.Fatalf("a failure must not be cached: %v", err)
	}
}

// A transport error must not carry the configured address: it can hold a credential in its query, and the
// message reaches CLI and MCP output.
func TestTransportErrorsDoNotExposeTheConfiguredAddress(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	t.Setenv(EnvURL, srv.URL+"/search?key=SECRET-TOKEN")
	t.Setenv("TRVL_ALLOW_LOCAL_PROVIDERS", "1")
	srv.Close() // nothing listens: the request fails in transport
	_, err := Lookup(context.Background(), "leaky-place-xyz")
	if err == nil {
		t.Fatal("expected a transport error")
	}
	if strings.Contains(err.Error(), "SECRET-TOKEN") || strings.Contains(err.Error(), "/search") {
		t.Fatalf("the error exposes the configured address: %v", err)
	}
}

// A redirect with a Location Go cannot parse puts that Location in its own error text; it can hold a
// credential too, so it must not reach the message either.
func TestRedirectErrorsDoNotExposeTheLocation(t *testing.T) {
	useServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Location", "http://[bad/%zz?key=SECRET-REDIRECT")
		w.WriteHeader(http.StatusFound)
	})
	_, err := Lookup(context.Background(), "redirect-place-xyz")
	if err == nil {
		t.Fatal("expected an error for an unusable redirect")
	}
	if strings.Contains(err.Error(), "SECRET-REDIRECT") {
		t.Fatalf("the error exposes the redirect target: %v", err)
	}
}

func TestBlankPlaceNamesSendNoRequest(t *testing.T) {
	var n atomic.Int64
	useServer(t, func(w http.ResponseWriter, r *http.Request) { n.Add(1); _, _ = w.Write([]byte(oneHit)) })
	for _, q := range []string{"", "   ", "\t\n"} {
		if _, err := Lookup(context.Background(), q); err == nil {
			t.Errorf("Lookup(%q) must fail", q)
		}
		if p, ok := Cached(q); ok {
			t.Errorf("Cached(%q) = %+v, want nothing", q, p)
		}
	}
	if n.Load() != 0 {
		t.Fatalf("blank names sent %d requests, want 0", n.Load())
	}
}

func TestNoResultsNamesThePlace(t *testing.T) {
	useServer(t, func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(`[]`)) })
	_, err := Lookup(context.Background(), "nowhere-place-xyz")
	if err == nil || !strings.Contains(err.Error(), "no geocoding results") || !strings.Contains(err.Error(), "nowhere-place-xyz") {
		t.Fatalf("err = %v", err)
	}
}

func TestReturnedBoundsAreACopy(t *testing.T) {
	useServer(t, func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(oneHit)) })
	a, _ := Lookup(context.Background(), "copy-place-xyz")
	a.Bounds.South = -1
	b, _ := Lookup(context.Background(), "copy-place-xyz")
	if b.Bounds.South != 59.8 {
		t.Fatalf("a caller edited the cached bounds: %+v", b.Bounds)
	}
}

// A local server without the opt-in is refused by the guard, and the refusal says what to set.
func TestLoopbackServerWithoutTheOptInNamesTheSetting(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(oneHit)) }))
	defer srv.Close()
	t.Setenv(EnvURL, srv.URL+"/search")
	t.Setenv("TRVL_ALLOW_LOCAL_PROVIDERS", "")
	_, err := Lookup(context.Background(), "refused-place-xyz")
	if err == nil || !strings.Contains(err.Error(), "TRVL_ALLOW_LOCAL_PROVIDERS") {
		t.Fatalf("err = %v, want it to name TRVL_ALLOW_LOCAL_PROVIDERS", err)
	}
}
