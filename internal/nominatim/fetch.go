package nominatim

import (
	"context"
	"errors"
)

// fetch is a placeholder until the request code is moved in (see the 11558 design).
func fetch(ctx context.Context, query string) (Place, error) {
	return Place{}, errors.New("nominatim: lookup not wired yet")
}
