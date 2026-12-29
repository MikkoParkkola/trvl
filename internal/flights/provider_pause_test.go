package flights

import (
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/MikkoParkkola/trvl/internal/models"
	"golang.org/x/time/rate"
)

// answering is a transport that gives every request the same reply.
type answering struct {
	status int
	header http.Header
	asked  atomic.Int32
}

func (a *answering) RoundTrip(req *http.Request) (*http.Response, error) {
	a.asked.Add(1)
	header := a.header
	if header == nil {
		header = http.Header{}
	}
	return &http.Response{StatusCode: a.status, Header: header, Body: http.NoBody, Request: req}, nil
}

func refusingKiwi(t *testing.T, a *answering) {
	t.Helper()
	client, limiter, refused := kiwiClient, kiwiLimiter, kiwiRefused
	t.Cleanup(func() { kiwiClient, kiwiLimiter, kiwiRefused = client, limiter, refused })
	kiwiClient = &http.Client{Transport: a, CheckRedirect: client.CheckRedirect}
	kiwiLimiter, kiwiRefused = rate.NewLimiter(rate.Inf, 1), &providerPause{}
}

// Whatever part of a search Kiwi refuses, no other part asks it again.
func TestKiwi_NotAskedAgainAfterARefusal(t *testing.T) {
	for _, tt := range []struct {
		name   string
		status int
		header http.Header
		want   int32
	}{
		{"429 without a time", http.StatusTooManyRequests, nil, 1},
		{"403", http.StatusForbidden, nil, 1},
		{"429 with a time", http.StatusTooManyRequests, http.Header{"Retry-After": {"30"}}, 1},
		{"overloaded, with a time", http.StatusServiceUnavailable, http.Header{"Retry-After": {"30"}}, 1},
		{"overloaded, no time", http.StatusServiceUnavailable, nil, 2},
		{"bad gateway, with a time", http.StatusBadGateway, http.Header{"Retry-After": {"30"}}, 1},
	} {
		t.Run(tt.name, func(t *testing.T) {
			kiwi := &answering{status: tt.status, header: tt.header}
			refusingKiwi(t, kiwi)
			for _, day := range []string{"2027-02-10", "2027-02-11"} {
				_, err := SearchKiwiFlights(t.Context(), "AMS", "LIS", day, "EUR", SearchOptions{Adults: 1})
				if err == nil || tt.status != http.StatusBadGateway && models.ClassifyProviderError(err) != models.StatusRateLimited {
					t.Errorf("%s: %v; want it to say rate limited", day, err)
				}
			}
			if n := kiwi.asked.Load(); n != tt.want {
				t.Errorf("%d requests, want %d", n, tt.want)
			}
		})
	}
}

func TestProviderPause_EndsAndKeepsTheLongest(t *testing.T) {
	p := &providerPause{name: "x"}
	p.note(time.Hour)
	p.note(0)
	if p.refusal() == nil {
		t.Error("a shorter pause ended the longer one")
	}
	p.until = time.Now().Add(-time.Millisecond)
	if err := p.refusal(); err != nil {
		t.Errorf("after the pause: %v", err)
	}
}

// The next trvl command keeps to the pause of the one before it.
func TestProviderPause_OutlivesTheCommand(t *testing.T) {
	storeEnv(t)
	(&providerPause{name: "x"}).note(time.Hour)
	next := &providerPause{name: "x"}
	if left := next.left(); left < 59*time.Minute || left > time.Hour {
		t.Errorf("the next command waits %s, want about an hour", left)
	}
	next.note(time.Minute)
	if left := (&providerPause{name: "x"}).left(); left < 59*time.Minute {
		t.Errorf("a shorter pause replaced the stored one: %s left", left)
	}
	if (&providerPause{name: "y"}).left() != 0 {
		t.Error("one source's refusal stops another")
	}
	far := time.Now().Add(48 * time.Hour)
	if err := os.Chtimes(next.file(), far, far); err != nil {
		t.Fatal(err)
	}
	if left := (&providerPause{name: "x"}).left(); left != 0 {
		t.Errorf("a damaged file switches the source off for %s", left)
	}
}

// A refusal stops the searches that follow it too, also one without a time.
func TestSkiplagged_PausesAfterARefusal(t *testing.T) {
	for _, tt := range []struct {
		status int
		after  string
		want   int32
	}{
		{http.StatusForbidden, "", 1},
		{http.StatusTooManyRequests, "", 1},
		{http.StatusTooManyRequests, "30", 1},
		{http.StatusServiceUnavailable, "30", 1},
		{http.StatusServiceUnavailable, "", 2},
		{http.StatusBadGateway, "30", 1},
	} {
		var asked atomic.Int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			asked.Add(1)
			if tt.after != "" {
				w.Header().Set("Retry-After", tt.after)
			}
			w.WriteHeader(tt.status)
		}))
		t.Cleanup(srv.Close)
		t.Cleanup(skiplaggedSetEndpointForTest(srv.URL))
		for range 2 {
			if _, err := skiplaggedMCPCall(t.Context(), "x", nil); err == nil {
				t.Error("a refusal was no error")
			}
		}
		if n := asked.Load(); n != tt.want {
			t.Errorf("HTTP %d, Retry-After %q: %d requests, want %d", tt.status, tt.after, n, tt.want)
		}
	}
}

// A source's reply must not send trvl to another address, such as one inside
// the user's own network.
func TestSources_FollowNoRedirectElsewhere(t *testing.T) {
	for name, client := range map[string]*http.Client{"kiwi": kiwiClient, "skiplagged": skiplaggedHTTPClient} {
		for to, want := range map[string]int32{
			"https://mcp.kiwi.com/v2":       5, // followed, up to the limit
			"http://mcp.kiwi.com/v2":        1,
			"https://127.0.0.1/admin":       1,
			"https://mcp.kiwi.com.invalid/": 1,
		} {
			a := &answering{status: http.StatusTemporaryRedirect, header: http.Header{"Location": {to}}}
			asking := &http.Client{Transport: a, CheckRedirect: client.CheckRedirect}
			resp, err := asking.Post(kiwiMCPEndpoint, "application/json", strings.NewReader("{}"))
			if err != nil {
				t.Fatal(err)
			}
			_ = resp.Body.Close()
			if n := a.asked.Load(); n != want {
				t.Errorf("%s to %s: %d requests, want %d", name, to, n, want)
			}
		}
	}
}
