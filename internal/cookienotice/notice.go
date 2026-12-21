// Package cookienotice tells the user, once per site, that trvl is reading
// their browser's cookies for that site (MIK-9169). The reads stay on by
// default; the notice makes them visible and names the switch that stops them.
//
// Called from internal/providers and internal/cookies after their decline
// checks, so it imports nothing from either (no import cycle).
// internal/consent stays the home of the decline rules alone.
package cookienotice

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode"
	"unicode/utf8"

	"golang.org/x/net/idna"
	"golang.org/x/net/publicsuffix"

	"github.com/MikkoParkkola/trvl/internal/atomicjson"
	"github.com/MikkoParkkola/trvl/internal/filelock"
)

// fileName is the record of the sites already announced, kept in ~/.trvl and
// disclosed in the README. A lock file beside it serialises updates.
const fileName = "browser_cookie_notices.json"

// maxRecordBytes bounds the read of the record: a list of site names stays far
// below it, so a larger file is not a record trvl wrote and counts as
// unreadable.
const maxRecordBytes = 64 << 10

var (
	// stateDir finds ~/.trvl; tests replace it. Under go test the default
	// gives none, so no test anywhere writes the real home directory (the same
	// rule as the Google refusal record in internal/batchexec).
	stateDir = func() (string, error) {
		if testing.Testing() {
			return "", nil
		}
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		return filepath.Join(home, ".trvl"), nil
	}

	mu        sync.Mutex
	announced = map[string]bool{} // this process: the fallback when the record cannot be used
)

func resetProcessMemory() {
	mu.Lock()
	announced = map[string]bool{}
	lastWriteErr = nil
	mu.Unlock()
}

// lockWait is how long Announce waits for the record's file lock. Another trvl
// process holds it only for a read and a tiny write, so a longer wait only ever
// delays the browser-cookie read that called Announce. When the wait runs out
// the notice falls back to once per process: in that rare case a site can be
// announced again by another process (MIK-11522).
const lockWait = 25 * time.Millisecond

// Announce prints a single stderr line, kept off stdout so results and JSON
// stay clean, the first time trvl reads browser cookies for the site that host
// belongs to (its registrable domain, so www.booking.com and
// secure.booking.com are one site). The record is per home directory; when it
// cannot be read, locked or written, the fallback is once per process. A
// contended lock is waited for at most lockWait, and a record path that is not
// a regular file (a symlink, a FIFO, a device) counts as unreadable.
func Announce(host string) {
	site := Site(host)
	if site == "" {
		return
	}
	mu.Lock()
	defer mu.Unlock()
	if announced[site] {
		return
	}
	path := recordPath()
	canStore := false
	if path != "" {
		ctx, cancel := context.WithTimeout(context.Background(), lockWait)
		defer cancel()
		if unlock, err := filelock.Lock(ctx, path+".lock"); err == nil {
			defer unlock()
			canStore = true
		}
	}
	sites, readable := readSites(path)
	if sites[site] {
		announced[site] = true
		return
	}
	// The line goes to stderr directly, not through slog: a quiet log level
	// or a custom handler must not swallow it.
	// The Keychain hint is there because macOS can raise a prompt naming no
	// app. Only a written line is recorded; if stderr fails, the read still
	// happens and a later read retries the notice.
	if !warn(site) {
		return
	}
	announced[site] = true
	if canStore && readable {
		sites[site] = true
		writeSites(path, sites)
	}
}

// output names the notice's destination, looked up per call so a test that
// swaps os.Stderr for a file catches the line. Tests here may replace it with
// a writer that fails.
var output = func() io.Writer { return os.Stderr }

// warn prints the notice; false means the write failed.
func warn(site string) bool {
	_, err := fmt.Fprintf(output(),
		"trvl: about to read your browser's cookie store for %s (said once per site; macOS may show a Keychain prompt); to stop it, set TRVL_NO_BROWSER_COOKIES=1\n", site)
	return err == nil
}

// Site reduces a host (or a bare domain) to its registrable domain, the one
// site key trvl uses for both this notice and site-wide cookie-cache
// invalidation. An IP address or a name the public-suffix list cannot place
// stays as it is. A non-ASCII name is its punycode spelling (so the Unicode and
// the punycode form are one site), and a letter that only lower-cases to an
// ASCII one stays a different site.
func Site(host string) string {
	host = strings.TrimSpace(host)
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	// After the port is gone, so "booking.com.:443" and ".booking.com" lose
	// their dots too: two spellings of one host are one site.
	host = strings.Trim(host, ".")
	// Fold case letter by letter, but never let a non-ASCII letter fold to an
	// ASCII one (the Kelvin sign, the dotted capital I): such a letter would
	// turn a lookalike into the real site. Then encode as punycode. Punycode
	// maps nothing; a name it cannot encode has no site, never a spelling
	// that was folded behind the user's back.
	ascii, err := idna.Punycode.ToASCII(strings.Map(foldKeepingNonASCII, host))
	if err != nil {
		return ""
	}
	host = ascii
	if host == "" || net.ParseIP(host) != nil {
		return host
	}
	if site, err := publicsuffix.EffectiveTLDPlusOne(host); err == nil {
		return site
	}
	return host
}

// foldKeepingNonASCII lower-cases a letter except where that would turn a
// non-ASCII letter into an ASCII one.
func foldKeepingNonASCII(r rune) rune {
	lower := unicode.ToLower(r)
	if r >= utf8.RuneSelf && lower < utf8.RuneSelf {
		return r
	}
	return lower
}

func recordPath() string {
	dir, err := stateDir()
	if err != nil || dir == "" {
		return ""
	}
	return filepath.Join(dir, fileName)
}

// readSites loads the record. A missing file is an empty, writable record; a
// file that exists but cannot be read or parsed is reported as unreadable, so
// the caller does not overwrite the sites already recorded in it. So is a path
// that is not a regular file (a symlink, a FIFO, a device): reading one could
// block, or read a file elsewhere (MIK-11522). On unix the file is opened
// without following a link and without waiting on a FIFO, and the opened
// descriptor is what is checked and read, so no swap of the path can slip
// between the check and the read. Windows checks the path just before the open
// (see record_open_windows.go).
func readSites(path string) (map[string]bool, bool) {
	sites := map[string]bool{}
	if path == "" {
		return sites, false
	}
	// The path is ~/.trvl plus a fixed file name, never user input; Clean makes
	// that explicit to the reader and to gosec (G304).
	clean := filepath.Clean(path)
	f, err := openRecord(clean)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return sites, true
	case err != nil:
		return sites, false
	}
	defer func() { _ = f.Close() }()
	// The opened descriptor is what is checked and read, so nothing can be
	// swapped in between.
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return sites, false
	}
	raw, err := io.ReadAll(io.LimitReader(f, maxRecordBytes+1))
	if err != nil || len(raw) > maxRecordBytes {
		return sites, false
	}
	var list []string
	if json.Unmarshal(raw, &list) != nil {
		return sites, false
	}
	for _, s := range list {
		sites[s] = true
	}
	return sites, true
}

// writeSites stores the record through the repo's single atomic writer
// (0600 file, 0700 directory, rename over the old file). Failure is silent:
// the notice has already been shown, and the process remembers it.
func writeSites(path string, sites map[string]bool) {
	list := make([]string, 0, len(sites))
	for s := range sites {
		list = append(list, s)
	}
	sort.Strings(list)
	// A failed write is not reported to the user (the notice was already
	// shown); it is kept for tests, which check the writer was reached.
	lastWriteErr = atomicjson.Write(path, list)
}

// lastWriteErr is the outcome of the most recent record write. Read only by
// tests; guarded by mu like the rest of Announce's state.
var lastWriteErr error
