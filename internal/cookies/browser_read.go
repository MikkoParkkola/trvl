package cookies

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os/exec"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/MikkoParkkola/trvl/internal/logredact"

	"github.com/MikkoParkkola/trvl/internal/consent"
)

// ErrBrowserReadDeclined is returned when the user has declined browser access
// and something asked to drive their browser anyway. It is distinct from the
// "browser reading disabled" error above on purpose: that one means an
// automated context switched the feature off, this one means the user did, and
// a test that cannot tell them apart proves nothing about the decline.
var ErrBrowserReadDeclined = errors.New("browser page read declined (unset " + consent.CookiesEnv + " to enable)")

// BrowserReadPage opens a URL in the user's default browser, waits for the page
// to load, then reads the rendered page text via macOS osascript (AppleScript).
//
// IMPORTANT: This function is a LAST RESORT for one-time CAPTCHA solving only.
// It must NOT be used for normal automated searches — it opens a browser window
// which is disruptive and defeats the purpose of a CLI tool.
//
// For normal provider searches, use the silent cookie-based approach instead:
//   - cookies.BrowserCookies(domain) — silently extracts cookies via nab (no browser opened)
//   - Use extracted cookies with an HTTP client (batchexec.ChromeHTTPClient())
//   - If no cookies available, fall back to reference schedule without opening browser
//
// SkipBrowserRead defaults to false but should be set to true in all automated
// contexts (tests, CI, background searches). Only set false when explicitly
// prompting the user to complete a CAPTCHA challenge.
var SkipBrowserRead bool

// pageIfPermitted is the post-read consent gate for the real-browser page read,
// the text-shaped sibling of HeaderIfPermitted and of providers.permittedAfterRead.
//
// Round 12 of review found why the entry checks below are not enough on their
// own. Driving the user's Chrome or Safari through osascript takes SECONDS — a
// window opens, a page loads, a challenge may be solved by hand — and the entry
// check decides the question before any of that. A decline arriving during the
// read lost: the read completed afterwards and the logged-in page text was
// returned, and the caching wrapper then persisted it for the whole TTL. Same
// race the cookie readers had, in a different currency.
//
// So the check is re-asked on the way out, on the value, immediately before it
// can escape. It returns the declined sentinel rather than an empty string so a
// caller cannot mistake a refusal for a page that simply would not load.
func pageIfPermitted(text string) (string, error) {
	if Disabled() {
		return "", ErrBrowserReadDeclined
	}
	return text, nil
}

func BrowserReadPage(ctx context.Context, url string, waitSeconds int) (text string, err error) {
	// Every successful return leaves through the post-read gate, including the
	// per-browser loop below: the read is the slow part and a decline arriving
	// during it has to win.
	defer func() {
		if err == nil {
			text, err = pageIfPermitted(text)
		}
	}()

	// The sixth path of this family, and the most visible of them: this one
	// activates the user's real Chrome or Safari via osascript and reads the
	// rendered page out of it. That uses their logged-in session, which is the
	// same interest TRVL_NO_BROWSER_COOKIES protects, so the same decline
	// governs it. The check is here at the seam rather than in the callers,
	// because a caller-side check is what the five earlier bypasses all were.
	if consent.CookiesDeclined() {
		return "", ErrBrowserReadDeclined
	}
	if SkipBrowserRead {
		return "", fmt.Errorf("browser reading disabled")
	}
	if runtime.GOOS != "darwin" {
		return "", fmt.Errorf("browser page reading requires macOS")
	}
	if waitSeconds <= 0 {
		waitSeconds = 4
	}

	// Try Chrome first, then Safari.
	for _, browser := range []string{"Google Chrome", "Safari"} {
		page, readErr := browserReadPageWith(ctx, browser, url, waitSeconds)
		if readErr != nil {
			slog.Debug("browser read failed", "browser", browser, "err", logredact.Err(readErr))
			continue
		}
		if len(page) > 100 {
			return page, nil
		}
	}
	return "", fmt.Errorf("could not read page from any browser")
}

// No longer called: the address reaches osascript as an argument. Kept with its
// tests until the owner rules on removing it together with the unused page-read
// pair.
// sanitizeURL removes characters that could enable AppleScript injection.
func sanitizeURL(url string) string {
	s := strings.ReplaceAll(url, `"`, "")
	return strings.ReplaceAll(s, `\`, "")
}

// browserReadPageWith opens a URL in a specific browser and reads the rendered text.
func browserReadPageWith(ctx context.Context, browser, url string, waitSeconds int) (string, error) {
	// Open the URL in the browser.
	openScript := fmt.Sprintf(`on run argv
set theURL to item 2 of argv
tell application "%s"
	activate
	if (count of windows) = 0 then
		make new window
	end if
	set URL of active tab of front window to theURL
end tell
end run`, browser)

	if browser == "Safari" {
		openScript = `on run argv
set theURL to item 2 of argv
tell application "Safari"
	activate
	if (count of documents) = 0 then
		make new document
	end if
	set URL of front document to theURL
end tell
end run`
	}

	// #nosec G204 -- fixed osascript executable; browser is from the two-value
	// allowlist above and the address is an argument, not script text.
	cmd := exec.CommandContext(ctx, "osascript", "-e", openScript, "open", url)
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("open %s: %w", browser, err)
	}

	// Wait for page to render.
	if err := waitForBrowserRender(ctx, time.Duration(waitSeconds)*time.Second); err != nil {
		return "", err
	}

	// Read the rendered page text.
	readScript := fmt.Sprintf(`tell application "%s"
	execute front window's active tab javascript "document.body.innerText"
end tell`, browser)

	if browser == "Safari" {
		readScript = `tell application "Safari"
	do JavaScript "document.body.innerText" in front document
end tell`
	}

	// #nosec G204 -- fixed osascript executable and allowlisted browser script.
	readCmd := exec.CommandContext(ctx, "osascript", "-e", readScript)
	out, err := readCmd.Output()
	if err != nil {
		return "", fmt.Errorf("read %s page: %w", browser, err)
	}

	return strings.TrimSpace(string(out)), nil
}

func waitForBrowserRender(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return nil
	}
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

// BrowserReadPageCached reads a page via the browser, caching the result for the given TTL.
// Subsequent calls with the same URL return the cached text without opening the browser.
var browserPageCache = struct {
	sync.RWMutex
	entries map[string]browserCacheEntry
}{entries: make(map[string]browserCacheEntry)}

type browserCacheEntry struct {
	text    string
	expires time.Time
}

func BrowserReadPageCached(ctx context.Context, url string, waitSeconds int, ttl time.Duration) (string, error) {
	// The cache is checked BEFORE it is served, not only before it is filled.
	// Entries here are page text taken out of the user's logged-in session, and
	// serving one after the user declined is the same shape as the cookie-cache
	// bypass of the previous commit: harvested material replayed from a path the
	// user believed they had closed. Cheaper to refuse than to reason about
	// whether the window is reachable.
	if consent.CookiesDeclined() {
		return "", ErrBrowserReadDeclined
	}
	browserPageCache.RLock()
	entry, ok := browserPageCache.entries[url]
	browserPageCache.RUnlock()
	if ok && time.Now().Before(entry.expires) {
		slog.Debug("browser page cache hit", "url", logredact.URL(url))
		return entry.text, nil
	}

	text, err := BrowserReadPage(ctx, url, waitSeconds)
	if err != nil {
		return "", err
	}

	if err := cachePageIfPermitted(url, text, ttl); err != nil {
		return "", err
	}
	return text, nil
}

// cachePageIfPermitted stores page text read out of the user's logged-in browser
// session, re-checking the decline UNDER the write lock.
//
// Same reason the cookie vault re-checks under its own: the read that produced
// this text took seconds, so the decline may have arrived during it. The gate on
// BrowserReadPage stops the return value; this stops the COPY, which is the more
// durable half — a page persisted here outlives the request and would be served
// for the whole TTL, a refusal the user set and then cached away.
//
// It is a named function rather than an inline block so the refusal can be
// tested without a real browser on the machine.
func cachePageIfPermitted(url, text string, ttl time.Duration) error {
	browserPageCache.Lock()
	defer browserPageCache.Unlock()
	if Disabled() {
		return ErrBrowserReadDeclined
	}
	browserPageCache.entries[url] = browserCacheEntry{text: text, expires: time.Now().Add(ttl)}
	return nil
}
