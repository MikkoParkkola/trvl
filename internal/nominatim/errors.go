package nominatim

import (
	"context"
	"errors"
	"net"
	"net/url"
	"strings"

	"github.com/MikkoParkkola/trvl/internal/providers"
)

// scrubbed keeps an error's identity (errors.Is still works) while showing a cleaned message.
type scrubbed struct {
	msg string
	err error
}

func (s scrubbed) Error() string { return s.msg }
func (s scrubbed) Unwrap() error { return s.err }

// scrub removes the configured address, its credential and its query from a message.
func scrub(msg, base string) string {
	secrets := []string{base}
	if u, err := url.Parse(base); err == nil {
		if u.User != nil {
			secrets = append(secrets, u.User.String())
			if pw, ok := u.User.Password(); ok {
				secrets = append(secrets, pw)
			}
		}
		if u.RawQuery != "" {
			secrets = append(secrets, u.RawQuery)
			for _, vs := range u.Query() {
				secrets = append(secrets, vs...)
			}
		}
	}
	for _, s := range secrets {
		if s != "" {
			msg = strings.ReplaceAll(msg, s, "[redacted]")
		}
	}
	return msg
}

// describe turns a transport error into text that is safe to show. A transport error can name the request
// URL (query included) or a redirect's Location, and the configured address may hold a credential; the
// message reaches CLI and MCP output. Causes whose text carries no URL are kept, because they tell the
// user what to change: cancellation, deadline, a dial failure, and the guard's own refusals (a loopback
// or private destination, a private proxy, an authenticated proxy). The guard's proxy configuration error
// can quote the proxy setting, so it gets fixed text.
func describe(err error, base string) error {
	var ue *url.Error
	if errors.As(err, &ue) {
		err = ue.Err
	}
	msg := err.Error()
	var dial *net.OpError
	switch {
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		return err
	case errors.Is(err, providers.ErrDestinationRefused), errors.As(err, &dial):
		return scrubbed{msg: scrub(msg, base), err: err}
	case strings.HasPrefix(msg, "authenticated proxies are not supported"), strings.HasPrefix(msg, "proxy scheme "):
		return scrubbed{msg: scrub(msg, base), err: err}
	case strings.HasPrefix(msg, "resolve proxy configuration"):
		return errors.New("the proxy setting (HTTP_PROXY or HTTPS_PROXY) is not usable")
	}
	return errors.New("the server could not be reached or answered badly")
}
