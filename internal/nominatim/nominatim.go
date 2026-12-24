// Package nominatim owns the address of the geocoding server and the request
// limit that goes with it, so every caller in trvl shares one setting and one
// limit. The public OpenStreetMap server's usage policy counts the whole
// application, at most one request per second, and asks that an application be
// able to switch to another server without a new release.
package nominatim

import (
	"context"
	"fmt"
	"io"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

	"golang.org/x/time/rate"
)

// DefaultSearchURL is the public OpenStreetMap Nominatim search endpoint.
const DefaultSearchURL = "https://nominatim.openstreetmap.org/search"

// EnvURL names the environment variable that replaces the server address with
// the full search endpoint of another Nominatim server, for example a local one.
const EnvURL = "TRVL_NOMINATIM_URL"

// limiter holds the public server's one-request-per-second limit for the whole
// process.
var limiter = rate.NewLimiter(rate.Every(time.Second), 1)

// warnOut and warnOnce let an unusable setting be reported once per run.
var (
	warnOut  io.Writer = os.Stderr
	warnOnce           = new(sync.Once)
)

// searchURL is the search endpoint to use: the EnvURL setting when it is a
// usable http or https address, else the public server. A setting that is
// present but unusable is reported once on stderr, so nobody believes their own
// server is in use while places go to the public one.
func searchURL() string {
	v := strings.TrimSpace(os.Getenv(EnvURL))
	if v == "" {
		return DefaultSearchURL
	}
	if u, err := url.Parse(v); err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Hostname() != "" {
		return v
	}
	warnOnce.Do(func() {
		_, _ = fmt.Fprintf(warnOut, "trvl: %s is not a usable http(s) address; using the public Nominatim server\n", EnvURL)
	})
	return DefaultSearchURL
}

// requestURL is the search address base with the given parameters merged into any query it
// already carries.
func requestURL(base string, params url.Values) string {
	u, _ := url.Parse(base)
	q := u.Query()
	for k, vs := range params {
		q[k] = vs
	}
	u.RawQuery = q.Encode()
	u.Fragment = ""
	return u.String()
}

// isPublic reports whether endpoint names the public server, whatever the
// spelling of its host (case, trailing dot, explicit default port).
func isPublic(endpoint string) bool {
	pub, _ := url.Parse(DefaultSearchURL)
	u, err := url.Parse(endpoint)
	if err != nil {
		return false
	}
	norm := func(h string) string { return strings.TrimSuffix(strings.ToLower(h), ".") }
	return norm(u.Hostname()) == norm(pub.Hostname())
}

// wait blocks until a request to endpoint may go out. Only the public server is
// limited: a server the user points trvl at sets its own rules.
func wait(ctx context.Context, endpoint string) error {
	if !isPublic(endpoint) {
		return nil
	}
	return limiter.Wait(ctx)
}
