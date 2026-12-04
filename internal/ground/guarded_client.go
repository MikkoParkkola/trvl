package ground

import (
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/MikkoParkkola/trvl/internal/netguard"
	"github.com/MikkoParkkola/trvl/internal/providers"
)

// newGuardedHTTPClient is the one constructor for ground provider clients.
// Every connection, redirects included, dials through the providers package's
// destination policy, so no request can reach a loopback, private or
// link-local address, and a redirect may not leave TLS (#922).
func newGuardedHTTPClient() *http.Client {
	return &http.Client{
		Timeout:       30 * time.Second,
		Transport:     providers.GuardedTransport(),
		CheckRedirect: refuseTLSDowngrade,
	}
}

// refuseTLSDowngrade keeps Go's ten-redirect limit and checks every redirect
// target itself: it must be HTTPS (every ground endpoint is, so any plain-HTTP
// hop is a downgrade, whatever the chain looked like before it), and it must
// pass the providers destination check, which refuses localhost and private,
// loopback and link-local IP literals by URL. Hostnames are still checked at
// dial time by the guarded transport, after DNS.
func refuseTLSDowngrade(req *http.Request, via []*http.Request) error {
	if len(via) >= 10 {
		return errors.New("stopped after 10 redirects")
	}
	if req.URL.Scheme != "https" {
		return fmt.Errorf("%w: redirect to %s, only https is allowed", netguard.ErrDestinationRefused, req.URL.Scheme)
	}
	return providers.CheckDestinationURL(req.URL.String())
}
