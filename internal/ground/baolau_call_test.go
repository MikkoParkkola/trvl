package ground

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/MikkoParkkola/trvl/internal/models"
)

// baolauFake is a stand-in for the Baolau MCP endpoint. It records every
// request body and answers from its fields.
type baolauFake struct {
	mu       sync.Mutex
	bodies   []map[string]any
	status   int           // 0 = 200
	retry    string        // Retry-After header
	toolErr  string        // when set, a tool error with this text
	answer   []byte        // structured answer; default the invented one
	delay    time.Duration // held before answering
	inFlight atomic.Int32
	maxSeen  atomic.Int32
}

func (f *baolauFake) count() int { f.mu.Lock(); defer f.mu.Unlock(); return len(f.bodies) }

func (f *baolauFake) args(i int) map[string]any {
	f.mu.Lock()
	defer f.mu.Unlock()
	p, _ := f.bodies[i]["params"].(map[string]any)
	a, _ := p["arguments"].(map[string]any)
	return a
}

// baolauTestPath is the fake endpoint's own path.
const baolauTestPath = "/baolau-test-mcp"

func useBaolauFake(t *testing.T, f *baolauFake) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Own path: a stray request to a reused port is never counted.
		if r.URL.Path != baolauTestPath {
			http.NotFound(w, r)
			return
		}
		n := f.inFlight.Add(1)
		defer f.inFlight.Add(-1)
		for {
			m := f.maxSeen.Load()
			if n <= m || f.maxSeen.CompareAndSwap(m, n) {
				break
			}
		}
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		f.mu.Lock()
		f.bodies = append(f.bodies, body)
		f.mu.Unlock()
		time.Sleep(f.delay)
		if f.status != 0 {
			if f.retry != "" {
				w.Header().Set("Retry-After", f.retry)
			}
			w.WriteHeader(f.status)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		if f.toolErr != "" {
			_ = json.NewEncoder(w).Encode(bm{"jsonrpc": "2.0", "id": 1, "result": bm{"isError": true, "content": []bm{{"type": "text", "text": f.toolErr}}}})
			return
		}
		ans := f.answer
		if ans == nil {
			ans = baolauInventedJSON()
		}
		_ = json.NewEncoder(w).Encode(bm{"jsonrpc": "2.0", "id": 1, "result": bm{"isError": false, "structuredContent": json.RawMessage(ans), "content": []bm{{"type": "text", "text": "ok"}}}})
	}))
	t.Cleanup(srv.Close)
	oc, ou, ol, on, op := baolauClient, baolauMCPURL, baolauLimiter, baolauNow, baolauPlaceLookup
	baolauClient, baolauMCPURL, baolauLimiter = srv.Client(), srv.URL+baolauTestPath, newProviderLimiter(0)
	baolauNow = func() time.Time { return baolauTestNow }
	baolauPlaceLookup = func(_ context.Context, name string) (baolauPlace, error) {
		return baolauPlace{Country: "VN", City: name}, nil
	}
	baolauResetPause()
	t.Cleanup(func() {
		baolauClient, baolauMCPURL, baolauLimiter, baolauNow, baolauPlaceLookup = oc, ou, ol, on, op
		baolauResetPause()
	})
}

func baolauSearch(ctx context.Context, typ string) ([]models.GroundRoute, error) {
	return SearchBaolau(ctx, "Hue", "Hoi An", baolauTestDate, SearchOptions{Currency: "EUR", Type: typ})
}

func TestBaolauSendsOneSearchRoutesCallWithCurrencyAndNoModeByDefault(t *testing.T) {
	f := &baolauFake{}
	useBaolauFake(t, f)
	routes, err := baolauSearch(context.Background(), "")
	if err != nil && !strings.Contains(err.Error(), "25 of 51") {
		t.Fatalf("err = %v", err)
	}
	if len(routes) != 5 || f.count() != 1 {
		t.Fatalf("routes %d, requests %d, want 5 and 1", len(routes), f.count())
	}
	a := f.args(0)
	if a["origin"] != "Hue" || a["destination"] != "Hoi An" || a["date"] != baolauTestDate || a["currency"] != "EUR" {
		t.Errorf("arguments = %v", a)
	}
	if _, has := a["mode"]; has {
		t.Errorf("mode sent without a type filter: %v", a)
	}
	for _, m := range f.bodies {
		method, _ := m["method"].(string)
		if method != "tools/call" {
			t.Errorf("method %q: no initialize or session is needed", method)
		}
		if p, _ := m["params"].(map[string]any); p["name"] != "search_routes" {
			t.Errorf("tool %v: only search_routes may ever be called", p["name"])
		}
	}
}

func TestBaolauSendsModeOnlyForATypeFilter(t *testing.T) {
	f := &baolauFake{}
	useBaolauFake(t, f)
	_, _ = baolauSearch(context.Background(), "train")
	if f.args(0)["mode"] != "train" {
		t.Errorf("arguments = %v, want mode train", f.args(0))
	}
}

func TestBaolauRefusalStopsEveryCallForFifteenMinutes(t *testing.T) {
	f := &baolauFake{status: http.StatusTooManyRequests, retry: "120"}
	useBaolauFake(t, f)
	_, err := baolauSearch(context.Background(), "")
	if !errors.Is(err, models.ErrRateLimited) {
		t.Fatalf("err = %v, want ErrRateLimited", err)
	}
	if _, err = baolauSearch(context.Background(), ""); !errors.Is(err, models.ErrRateLimited) || f.count() != 1 {
		t.Fatalf("second search: err %v, requests %d; want no request during the pause", err, f.count())
	}
	now := baolauTestNow.Add(14 * time.Minute)
	baolauNow = func() time.Time { return now }
	if _, err = baolauSearch(context.Background(), ""); f.count() != 1 {
		t.Fatalf("14 min after a refusal a request went out (%d)", f.count())
	}
	now = baolauTestNow.Add(16 * time.Minute)
	f.status = 0
	if _, err = baolauSearch(context.Background(), ""); f.count() != 2 {
		t.Fatalf("after the pause one request must go out, got %d (err %v)", f.count(), err)
	}
}

func TestBaolauRetryAfterLongerThanFifteenMinutesIsHonouredUpToAnHour(t *testing.T) {
	for retry, wantPause := range map[string]time.Duration{"1800": 30 * time.Minute, "999999": time.Hour} {
		f := &baolauFake{status: http.StatusTooManyRequests, retry: retry}
		useBaolauFake(t, f)
		_, _ = baolauSearch(context.Background(), "")
		now := baolauTestNow.Add(wantPause - time.Minute)
		baolauNow = func() time.Time { return now }
		_, _ = baolauSearch(context.Background(), "")
		if f.count() != 1 {
			t.Errorf("Retry-After %s: request sent %v into a %v pause", retry, wantPause-time.Minute, wantPause)
		}
	}
}

func TestBaolauForbiddenAndQuotaTextAreRefusals(t *testing.T) {
	for name, f := range map[string]*baolauFake{
		"403":  {status: http.StatusForbidden},
		"text": {toolErr: "Rate limit exceeded, try again in an hour"},
	} {
		useBaolauFake(t, f)
		if _, err := baolauSearch(context.Background(), ""); !errors.Is(err, models.ErrRateLimited) {
			t.Errorf("%s: err = %v, want ErrRateLimited", name, err)
		}
	}
}

func TestBaolauPlainServerErrorIsNotACooldown(t *testing.T) {
	f := &baolauFake{status: http.StatusInternalServerError}
	useBaolauFake(t, f)
	if _, err := baolauSearch(context.Background(), ""); err == nil {
		t.Fatal("a 500 must be an error")
	}
	f.status = 0
	if _, _ = baolauSearch(context.Background(), ""); f.count() != 2 {
		t.Errorf("a 500 must not start the refusal pause (requests %d)", f.count())
	}
}

func TestBaolauRefusalTextIsCleanedAndBounded(t *testing.T) {
	f := &baolauFake{toolErr: "quota\x1b[31m exceeded " + strings.Repeat("é", 400)}
	useBaolauFake(t, f)
	_, err := baolauSearch(context.Background(), "")
	if err == nil || strings.ContainsRune(err.Error(), 0x1b) || len(err.Error()) > 400 {
		t.Fatalf("error text not cleaned or bounded: %q", err)
	}
}

func TestBaolauOneRequestInFlightAndQueuedSearchCanCancel(t *testing.T) {
	f := &baolauFake{delay: 150 * time.Millisecond}
	useBaolauFake(t, f)
	var wg sync.WaitGroup
	for i := 0; i < 3; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); _, _ = baolauSearch(context.Background(), "") }()
	}
	wg.Wait()
	if f.maxSeen.Load() != 1 || f.count() != 3 {
		t.Fatalf("max in flight %d, requests %d; want 1 and 3", f.maxSeen.Load(), f.count())
	}
	g := &baolauFake{delay: 300 * time.Millisecond}
	useBaolauFake(t, g)
	done := make(chan struct{})
	go func() { _, _ = baolauSearch(context.Background(), ""); close(done) }()
	time.Sleep(60 * time.Millisecond)
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Millisecond)
	defer cancel()
	if _, err := baolauSearch(ctx, ""); err == nil {
		t.Fatal("a queued search with an expired deadline must fail")
	}
	<-done
	if g.count() != 1 {
		t.Errorf("the cancelled search sent a request (%d)", g.count())
	}
}
