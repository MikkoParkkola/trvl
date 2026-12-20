package providers

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/browserutils/kooky"

	"github.com/MikkoParkkola/trvl/internal/cookies"
)

// MIK-9169: a browser-cookie store read announces its site before it starts,
// and a declined read neither announces nor reads.

// noticeLog records, in order, each cookie notice and each store read.
type noticeLog struct {
	mu     sync.Mutex
	events []string
}

func (l *noticeLog) add(e string) {
	l.mu.Lock()
	l.events = append(l.events, e)
	l.mu.Unlock()
}

func (l *noticeLog) Enabled(context.Context, slog.Level) bool { return true }
func (l *noticeLog) WithAttrs([]slog.Attr) slog.Handler       { return l }
func (l *noticeLog) WithGroup(string) slog.Handler            { return l }
func (l *noticeLog) Handle(_ context.Context, rec slog.Record) error {
	if strings.Contains(rec.Message, "browser's cookie store") {
		var site string
		rec.Attrs(func(a slog.Attr) bool {
			if a.Key == "site" {
				site = a.Value.String()
			}
			return true
		})
		l.add("notice " + site)
	}
	return nil
}

var noticeSiteSeq atomic.Int64

// freshSite gives each test run its own domain, so a site announced by an
// earlier run in the same process (go test -count=N) cannot hide the notice.
func freshSite() string {
	return fmt.Sprintf("notice-%d-%d.com", time.Now().UnixNano(), noticeSiteSeq.Add(1))
}

func watchReads(t *testing.T) *noticeLog {
	t.Helper()
	log := &noticeLog{}
	oldLog, oldRead := slog.Default(), readCookies
	slog.SetDefault(slog.New(log))
	readCookies = func(context.Context, ...kooky.Filter) (kooky.Cookies, error) {
		log.add("read")
		return nil, nil
	}
	t.Cleanup(func() { slog.SetDefault(oldLog); readCookies = oldRead })
	return log
}

func TestAllowedCookieReadAnnouncesBeforeReading(t *testing.T) {
	t.Setenv("TRVL_ALLOW_BROWSER_COOKIES", "1")
	t.Setenv(cookies.DisableEnv, "")
	log := watchReads(t)
	site := freshSite()
	_, _, _ = browserCookiesForURLWithOutcome("https://www." + site + "/search")
	want := []string{"notice " + site, "read"}
	if strings.Join(log.events, ",") != strings.Join(want, ",") {
		t.Fatalf("events = %q, want %q (notice first, then the read)", log.events, want)
	}
}

func TestDeclinedCookieReadNeitherAnnouncesNorReads(t *testing.T) {
	t.Setenv("TRVL_ALLOW_BROWSER_COOKIES", "1")
	t.Setenv(cookies.DisableEnv, "1")
	log := watchReads(t)
	_, _, _ = browserCookiesForURLWithOutcome("https://www." + freshSite() + "/search")
	if len(log.events) != 0 {
		t.Fatalf("a declined read produced %q, want nothing", log.events)
	}
}

// Site-wide invalidation and the notice share one site rule: two shops under
// .co.uk are two sites, so forgetting one keeps the other's warm cookies.
func TestSiteInvalidationKeepsAnotherCoUkSite(t *testing.T) {
	const browser = "notice-test-browser"
	keep := browser + "\x00https://www.shop-two.co.uk/search"
	drop := browser + "\x00https://www.shop-one.co.uk/search"
	warmCache.mu.Lock()
	warmCache.entries[keep] = &warmCacheEntry{}
	warmCache.entries[drop] = &warmCacheEntry{}
	warmCache.mu.Unlock()
	t.Cleanup(func() {
		warmCache.mu.Lock()
		delete(warmCache.entries, keep)
		delete(warmCache.entries, drop)
		warmCache.mu.Unlock()
	})

	InvalidateWarmCacheForSite("https://secure.shop-one.co.uk/basket", browser)

	warmCache.mu.Lock()
	_, kept := warmCache.entries[keep]
	_, dropped := warmCache.entries[drop]
	warmCache.mu.Unlock()
	if dropped || !kept {
		t.Fatalf("after invalidating shop-one.co.uk: shop-one present=%v (want false), shop-two present=%v (want true)", dropped, kept)
	}
}
