package flights

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/MikkoParkkola/trvl/internal/models"
)

// unnamedPause is how long a source is left alone after a refusal that names
// no time.
const unnamedPause = time.Minute

// maxPause bounds the time a source can name, so that one bad reply or a
// damaged file cannot switch it off for good.
const maxPause = 24 * time.Hour

// Each is checked where every request to its source is sent, so no search,
// sweep or savings check asks again while the source wants to be left alone.
var (
	kiwiRefused     = &providerPause{name: "kiwi"}
	skiplaggedPause = &providerPause{name: "skiplagged"}
)

// providerPause remembers until when a source asked not to be asked. The time
// is kept for the next trvl command too, as the modification time of an empty
// file.
type providerPause struct {
	name  string
	mu    sync.Mutex
	until time.Time
}

// file is empty when nothing may be stored, as under go test.
func (p *providerPause) file() string {
	dir := pageStoreDir()
	if dir == "" || p.name == "" {
		return ""
	}
	return filepath.Join(filepath.Dir(dir), p.name+"-refused")
}

// note keeps the latest time a refusal named. A file that cannot be written
// leaves the pause to this process.
func (p *providerPause) note(after time.Duration) {
	left := p.left()
	if after = min(after, maxPause); after <= left {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	until := time.Now().Add(after)
	if !until.After(p.until) {
		return
	}
	p.until = until
	if file := p.file(); file != "" {
		_ = os.MkdirAll(filepath.Dir(file), 0o700)
		_ = os.WriteFile(file, nil, 0o600)
		_ = os.Chtimes(file, until, until)
	}
}

// left is how long the source is still to be left alone, 0 when it is not.
func (p *providerPause) left() time.Duration {
	p.mu.Lock()
	defer p.mu.Unlock()
	left := time.Until(p.until)
	if info, err := os.Stat(p.file()); err == nil {
		if stored := time.Until(info.ModTime()); stored <= maxPause {
			left = max(left, stored)
		}
	}
	return max(left, 0)
}

// refusal is the error for a request that must not be sent yet, or nil.
func (p *providerPause) refusal() error {
	if left := p.left(); left > 0 {
		return fmt.Errorf("%s: refused an earlier request, not asked again for %s: %w", p.name, left.Round(time.Second), models.ErrRateLimited)
	}
	return nil
}

// pauseFor is how long the source of a refused reply is left alone. A source in
// trouble (5xx) has not refused, so it is left alone only for a time it names.
func pauseFor(resp *http.Response) time.Duration {
	after := parseRetryAfter(resp.Header.Get("Retry-After"))
	if after == 0 && resp.StatusCode < http.StatusInternalServerError {
		return unnamedPause
	}
	return after
}

// sameHostRedirect follows a redirect only within the host that was asked and
// only over HTTPS, so a source's reply cannot send trvl to another address.
func sameHostRedirect(req *http.Request, via []*http.Request) error {
	if len(via) < 5 && req.URL.Scheme == "https" && req.URL.Host == via[0].URL.Host {
		return nil
	}
	return http.ErrUseLastResponse
}
