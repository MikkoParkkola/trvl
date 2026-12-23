// Package nominatim owns the address of the geocoding server and the request
// limit that goes with it, so every caller in trvl shares one setting and one
// limit. The public OpenStreetMap server's usage policy counts the whole
// application, at most one request per second, and asks that an application be
// able to switch to another server without a new release.
package nominatim

import (
	"context"
	"net/url"
	"os"
	"strings"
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

// SearchURL is the search endpoint to use: the EnvURL setting when it is a
// usable http or https address, else the public server.
func SearchURL() string {
	v := strings.TrimSpace(os.Getenv(EnvURL))
	if u, err := url.Parse(v); err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != "" {
		return v
	}
	return DefaultSearchURL
}

// Wait blocks until a request to endpoint may go out. Only the public server is
// limited: a server the user points trvl at sets its own rules.
func Wait(ctx context.Context, endpoint string) error {
	pub, _ := url.Parse(DefaultSearchURL)
	u, err := url.Parse(endpoint)
	if err != nil || u.Host != pub.Host {
		return nil
	}
	return limiter.Wait(ctx)
}
