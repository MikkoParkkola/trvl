package providers

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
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

// noticeLog records each store read and what stderr held when it started.
// The notice goes to stderr itself, not through the logger (MIK-9169, round
// 3), so stderr is pointed at a file the read stub can look at.
type noticeLog struct {
	mu         sync.Mutex
	reads      int
	beforeRead string // stderr's content when the first read started
	stderrPath string
}

func (l *noticeLog) read() {
	raw, _ := os.ReadFile(l.stderrPath)
	l.mu.Lock()
	if l.reads == 0 {
		l.beforeRead = string(raw)
	}
	l.reads++
	l.mu.Unlock()
}

func (l *noticeLog) stderr() string {
	raw, _ := os.ReadFile(l.stderrPath)
	return string(raw)
}

var noticeSiteSeq atomic.Int64

// freshSite gives each test run its own domain, so a site announced by an
// earlier run in the same process (go test -count=N) cannot hide the notice.
func freshSite() string {
	return fmt.Sprintf("notice-%d-%d.com", time.Now().UnixNano(), noticeSiteSeq.Add(1))
}

func watchReads(t *testing.T) *noticeLog {
	t.Helper()
	log := &noticeLog{stderrPath: filepath.Join(t.TempDir(), "stderr")}
	f, err := os.Create(log.stderrPath)
	if err != nil {
		t.Fatal(err)
	}
	oldStderr, oldRead := os.Stderr, readCookies
	os.Stderr = f
	readCookies = func(context.Context, ...kooky.Filter) (kooky.Cookies, error) {
		log.read()
		return nil, nil
	}
	t.Cleanup(func() { os.Stderr = oldStderr; readCookies = oldRead; _ = f.Close() })
	return log
}

func TestAllowedCookieReadAnnouncesBeforeReading(t *testing.T) {
	t.Setenv("TRVL_ALLOW_BROWSER_COOKIES", "1")
	t.Setenv(cookies.DisableEnv, "")
	log := watchReads(t)
	site := freshSite()
	_, _, _ = browserCookiesForURLWithOutcome("https://www." + site + "/search")
	if log.reads != 1 {
		t.Fatalf("store reads = %d, want 1", log.reads)
	}
	if !strings.Contains(log.beforeRead, "browser's cookie store for "+site) {
		t.Fatalf("stderr when the read started = %q, want the notice for %s already there (notice first, then the read)", log.beforeRead, site)
	}
}

func TestDeclinedCookieReadNeitherAnnouncesNorReads(t *testing.T) {
	t.Setenv("TRVL_ALLOW_BROWSER_COOKIES", "1")
	t.Setenv(cookies.DisableEnv, "1")
	log := watchReads(t)
	_, _, _ = browserCookiesForURLWithOutcome("https://www." + freshSite() + "/search")
	if log.reads != 0 || strings.Contains(log.stderr(), "cookie store") {
		t.Fatalf("a declined read: %d reads, stderr %q; want neither", log.reads, log.stderr())
	}
}

// A stderr that cannot be written does not stop the read (reads stay on), and
// the site is not recorded, so the next read says the notice (lead ruling,
// round 3).
func TestFailingStderrDoesNotBlockTheRead(t *testing.T) {
	t.Setenv("TRVL_ALLOW_BROWSER_COOKIES", "1")
	t.Setenv(cookies.DisableEnv, "")
	log := watchReads(t)
	closed, err := os.CreateTemp(t.TempDir(), "closed")
	if err != nil {
		t.Fatal(err)
	}
	_ = closed.Close() // writes to it now fail
	open := os.Stderr
	os.Stderr = closed
	site := freshSite()
	_, _, _ = browserCookiesForURLWithOutcome("https://www." + site + "/search")
	if log.reads != 1 {
		t.Fatalf("store reads with a failing stderr = %d, want 1: the read must go ahead", log.reads)
	}
	os.Stderr = open
	_, _, _ = browserCookiesForURLWithOutcome("https://www." + site + "/search")
	if !strings.Contains(log.stderr(), "browser's cookie store for "+site) {
		t.Fatalf("after the failed notice the next read printed %q, want the notice again", log.stderr())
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
