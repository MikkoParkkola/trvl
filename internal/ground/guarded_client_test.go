package ground

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/netguard"
	"github.com/MikkoParkkola/trvl/internal/providers"
)

// Every ground provider client must dial through the providers package's
// destination policy, so neither a first request nor a redirect can reach a
// loopback, private or link-local address (#922).
func TestGroundClientsUseGuardedTransport(t *testing.T) {
	clients := map[string]*http.Client{
		"httpClient":             httpClient,
		"dbClient":               dbClient,
		"oebbClient":             oebbClient,
		"nsClient":               nsClient,
		"swissTransportClient":   swissTransportClient,
		"transitousClient":       transitousClient,
		"digitransitClient":      digitransitClient,
		"renfeClient":            renfeClient,
		"italoClient":            italoClient,
		"trenitaliaClient":       trenitaliaClient,
		"snalltagetClient":       snalltagetClient,
		"europeanSleeperClient":  europeanSleeperClient,
		"ferryhopperClient":      ferryhopperClient,
		"dfdsClient":             dfdsClient,
		"finnlinesClient":        finnlinesClient,
		"tallinkClient":          tallinkClient,
		"distribusionHTTPClient": distribusionHTTPClient,
	}
	for name, c := range clients {
		if _, ok := c.Transport.(*providers.GuardedRoundTripper); !ok {
			t.Errorf("%s uses %T, want *providers.GuardedRoundTripper", name, c.Transport)
		}
		if c.CheckRedirect == nil {
			t.Errorf("%s has no redirect policy; an https->http redirect would be followed", name)
		}
	}
}

func TestGuardedClientRefusesLoopback(t *testing.T) {
	t.Setenv(netguard.AllowLocalEnv, "")
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("request reached the loopback server")
	}))
	defer srv.Close()

	resp, err := newGuardedHTTPClient().Get(srv.URL)
	if resp != nil {
		_ = resp.Body.Close()
	}
	if !errors.Is(err, netguard.ErrDestinationRefused) {
		t.Fatalf("Get(loopback) err = %v, want ErrDestinationRefused", err)
	}
}

func TestRefuseTLSDowngrade(t *testing.T) {
	req := func(raw string) *http.Request {
		u, _ := url.Parse(raw)
		return &http.Request{URL: u}
	}
	start := []*http.Request{req("https://transport.opendata.ch/v1/connections")}
	if err := refuseTLSDowngrade(req("http://169.254.169.254/latest/meta-data/"), start); !errors.Is(err, netguard.ErrDestinationRefused) {
		t.Errorf("https->http redirect: err = %v, want ErrDestinationRefused", err)
	}
	if err := refuseTLSDowngrade(req("https://transport.opendata.ch/v1/other"), start); err != nil {
		t.Errorf("https->https redirect refused: %v", err)
	}
	ten := make([]*http.Request, 10)
	for i := range ten {
		ten[i] = start[0]
	}
	if err := refuseTLSDowngrade(req("https://transport.opendata.ch/v1/x"), ten); err == nil {
		t.Error("an eleventh redirect was allowed")
	}
}
