package nominatim

import (
	"context"
	"errors"
	"maps"
	"net/http"
	"strings"
	"sync"
	"time"

	"golang.org/x/sync/singleflight"

	"github.com/MikkoParkkola/trvl/internal/providers"
	"github.com/MikkoParkkola/trvl/internal/searchctx"
)

// Place is what a lookup found: where it is, its country and its extent.
type Place struct {
	Lat, Lon    float64
	CountryCode string // upper case; "" when Nominatim gave none
	DisplayName string
	Bounds      *providers.Bounds // nil when Nominatim gave none
	Address     map[string]string // Nominatim's address parts (city, state, ...); read-only for callers
}

// sharedBudget bounds one shared lookup: its time in our own request queue plus the request itself. The
// HTTP client caps the request alone at 15 s, so a lookup that waits long in the queue has less left.
const sharedBudget = 35 * time.Second

var (
	cacheMu sync.RWMutex
	cache   = map[string]Place{}
	flights singleflight.Group
	client  = &http.Client{Timeout: 15 * time.Second, Transport: providers.GuardedTransport()}
)

// key makes "Oslo", " oslo " and "OSLO" one place; Nominatim ignores case and extra spaces. It is scoped to
// the server in use, so a place is never answered from another server's cache (a test that points the
// setting at its own server starts with a cold cache).
func key(base, query string) string {
	name := strings.ToLower(strings.Join(strings.Fields(query), " "))
	if name == "" {
		return "" // a blank name is no place: no key, no cache entry, no request
	}
	return base + "\x00" + name
}

func cached(k string) (Place, bool) {
	if k == "" {
		return Place{}, false
	}
	cacheMu.RLock()
	defer cacheMu.RUnlock()
	p, ok := cache[k]
	return clone(p), ok
}

// Cached returns what an earlier Lookup found for the place, without any request. It is for callers
// that may use a position when one is known and must never cause a lookup (hotel name matching).
func Cached(query string) (Place, bool) { return cached(key(searchURL(), query)) }

func clone(p Place) Place {
	if p.Bounds != nil {
		b := *p.Bounds
		p.Bounds = &b
	}
	p.Address = maps.Clone(p.Address)
	return p
}

// Lookup resolves a place name. One process-wide cache and one in-flight request per place serve every
// caller, so a place costs one request however many packages and goroutines ask for it. The shared
// request is detached from any one caller's deadline: a caller that stops waiting only stops itself.
func Lookup(ctx context.Context, query string) (Place, error) {
	base := searchURL() // read once: the key and the request must name the same server
	k := key(base, query)
	if k == "" {
		return Place{}, errors.New("nominatim: empty place name")
	}
	if p, ok := cached(k); ok {
		return p, nil
	}
	if err := ctx.Err(); err != nil { // already cancelled: start no request nobody is waiting for
		return Place{}, err
	}
	ch := flights.DoChan(k, func() (any, error) {
		if p, ok := cached(k); ok { // a flight that just ended may have filled it after our miss
			return p, nil
		}
		sctx, cancel := searchctx.DetachedWithin(ctx, sharedBudget)
		defer cancel()
		p, err := fetch(sctx, base, strings.TrimSpace(query))
		if err != nil {
			return Place{}, err
		}
		cacheMu.Lock()
		cache[k] = p
		cacheMu.Unlock()
		return p, nil
	})
	select {
	case r := <-ch:
		return result(r)
	case <-ctx.Done():
		select { // a result that arrived at the same moment wins over the caller's deadline
		case r := <-ch:
			return result(r)
		default:
			return Place{}, ctx.Err()
		}
	}
}

func result(r singleflight.Result) (Place, error) {
	if r.Err != nil {
		return Place{}, r.Err
	}
	return clone(r.Val.(Place)), nil
}
