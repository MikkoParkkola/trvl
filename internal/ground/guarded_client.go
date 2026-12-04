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

// refuseTLSDowngrade keeps Go's ten-redirect limit and refuses any hop from
// https to a non-TLS URL.
func refuseTLSDowngrade(req *http.Request, via []*http.Request) error {
	if len(via) >= 10 {
		return errors.New("stopped after 10 redirects")
	}
	if len(via) > 0 && via[0].URL.Scheme == "https" && req.URL.Scheme != "https" {
		return fmt.Errorf("%w: redirect from https to %s", netguard.ErrDestinationRefused, req.URL.Scheme)
	}
	return nil
}
