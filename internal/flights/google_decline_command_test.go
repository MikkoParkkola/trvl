package flights

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	bx "github.com/MikkoParkkola/trvl/internal/batchexec"
	cred "github.com/MikkoParkkola/trvl/internal/flights/afklm"
)

// MIK-11488: one search command must not keep asking Google after Google has
// declined it. On 2026-12-18 one search command attempted ten Google requests in
// 16 seconds; the first two answers were status 9 (no data), which starts no
// cooldown, so the requests behind them went out. A round trip is the plainest
// case: the native round-trip request goes first, then the outbound and the
// inbound leg are each searched on their own.

const declinedStatusNineBody = ")]}'\n\n[[\"wrb.fr\",null,null,null,null,[9]],[\"di\",39],[\"af.httprm\",38,\"4880316778124188697\",30]]\n"

const declinedStatusThirteenBody = ")]}'\n\n[[\"wrb.fr\",null,null,null,null,[13]],[\"di\",34],[\"af.httprm\",34,\"-3156041446428095938\",33]]\n"

func noAFKLMCredential() (*cred.AFKLMProvider, error) {
	return nil, cred.ErrNoCredential
}

// googleCalls runs one round-trip search against a fake Google that gives every
// flights request the same answer, and returns how many requests reached it.
// Hermetic: the search runs on an injected client, which every other provider
// declines (see TestInjectedClientLeavesGoogleAsTheOnlyProvider), and the fake
// fails the test on any request that is not the flights RPC.
func googleCalls(t *testing.T, answer []byte) int32 {
	t.Helper()
	var arrived atomic.Int32
	fake := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, req *http.Request) {
		if !strings.Contains(req.URL.Path, "GetShoppingResults") {
			t.Errorf("unexpected request to the fake Google: %s %s", req.Method, req.URL.Path)
		}
		arrived.Add(1)
		_, _ = rw.Write(answer)
	}))
	defer fake.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	opts := roundTripOpts()

	_, _ = SearchFlightsWithClient(ctx, bx.NewTestClient(fake.URL), "MEL", "LST", "2027-04-08", opts)
	return arrived.Load()
}

func roundTripOpts() SearchOptions {
	var opts SearchOptions
	opts.ReturnDate = "2027-04-11"
	opts.Adults = 2
	opts.ProviderTimeout = 3 * time.Second
	opts.afklmNewProvider = noAFKLMCredential
	return opts
}

// The offline guarantee the tests above rest on, stated as a test: a search on
// an injected client (not the shared production client) is declined by every
// provider except Google, for the one-way legs and for the native round-trip
// pass, and the AFKLM constructor is the credential-less stub. If one of these
// starts returning true, the search tests would reach a live provider.
func TestInjectedClientLeavesGoogleAsTheOnlyProvider(t *testing.T) {
	client := bx.NewTestClient("http://127.0.0.1:1")
	for _, opts := range []SearchOptions{roundTripOpts(), {Adults: 2}} {
		eligible := map[string]bool{
			"kiwi":       kiwiSearchEligible(client, opts),
			"skiplagged": skiplaggedSearchEligible(client, opts),
			"ryanair":    ryanairSearchEligible(client, opts),
			"wizzair":    wizzairSearchEligible(client, opts),
			"transavia":  transaviaSearchEligible(client, opts),
			"easyjet":    easyjetSearchEligible(client, opts),
			"vueling":    vuelingSearchEligible(client, opts),
			"norwegian":  norwegianSearchEligible(client, opts),
		}
		for name, yes := range eligible {
			if yes {
				t.Errorf("provider %s is eligible on an injected client (ReturnDate %q)", name, opts.ReturnDate)
			}
		}
	}
	if _, err := noAFKLMCredential(); err == nil {
		t.Error("the AFKLM stub must return no credential")
	}
}

func TestRoundTripAsksGoogleOnceAfterAStatusNineDecline(t *testing.T) {
	if got := googleCalls(t, []byte(declinedStatusNineBody)); got != 1 {
		t.Fatalf("Google flights requests in one declined round-trip search = %d, want 1 (the native request only)", got)
	}
}

// Guard: status 13 already stops the command through the cooldown (passes today).
func TestRoundTripAsksGoogleOnceAfterAStatusThirteenRefusal(t *testing.T) {
	if got := googleCalls(t, []byte(declinedStatusThirteenBody)); got != 1 {
		t.Fatalf("Google flights requests in one refused round-trip search = %d, want 1", got)
	}
}

// Guard: a Google answer with flights does not stop the legs (passes today and
// must keep passing): the native request plus the outbound and inbound legs.
func TestRoundTripKeepsAskingGoogleWhenItAnswers(t *testing.T) {
	if got := googleCalls(t, makeTestFlightBody(t)); got < 3 {
		t.Fatalf("Google flights requests in one answered round-trip search = %d, want at least 3", got)
	}
}
