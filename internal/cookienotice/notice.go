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
	"io/fs"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/net/publicsuffix"

	"github.com/MikkoParkkola/trvl/internal/atomicjson"
	"github.com/MikkoParkkola/trvl/internal/filelock"
)

// fileName is the record of the sites already announced, kept in ~/.trvl and
// disclosed in the README. A lock file beside it serialises updates.
const fileName = "browser_cookie_notices.json"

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
	mu.Unlock()
}

// Announce logs one Warn line (stderr, never stdout where results and JSON
// go) the first time trvl reads browser cookies for the site that host
// belongs to (its registrable domain, so www.booking.com and
// secure.booking.com are one site). The record is per home directory; when it
// cannot be read, locked or written, the fallback is once per process.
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
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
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
	// Warn, through the program's logger, so it lands on stderr and a
	// default handler keeps it. Said once per site; the Keychain hint is
	// there because on macOS the read can raise a prompt that names no app.
	// The handler is called directly because, unlike slog.Warn, it reports
	// whether the line was written: a site is recorded only once the user
	// could have seen it.
	if !warn(site) {
		return
	}
	announced[site] = true
	if canStore && readable {
		sites[site] = true
		writeSites(path, sites)
	}
}

// warn logs the notice at Warn and reports whether it was written: false
// when the logger drops Warn or its write fails.
func warn(site string) bool {
	ctx := context.Background()
	h := slog.Default().Handler()
	if !h.Enabled(ctx, slog.LevelWarn) {
		return false
	}
	rec := slog.NewRecord(time.Now(), slog.LevelWarn,
		"about to read your browser's cookie store for this site (said once per site; macOS may show a Keychain prompt)", 0)
	rec.AddAttrs(slog.String("site", site), slog.String("decline_with", "TRVL_NO_BROWSER_COOKIES=1"))
	return h.Handle(ctx, rec) == nil
}

// Site reduces a host (or a bare domain) to its registrable domain, the one
// site key trvl uses for both this notice and site-wide cookie-cache
// invalidation. An IP address or a name the public-suffix list cannot place
// stays as it is.
func Site(host string) string {
	host = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(host)), ".")
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	if host == "" || net.ParseIP(host) != nil {
		return host
	}
	if site, err := publicsuffix.EffectiveTLDPlusOne(host); err == nil {
		return site
	}
	return host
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
// the caller does not overwrite the sites already recorded in it.
func readSites(path string) (map[string]bool, bool) {
	sites := map[string]bool{}
	if path == "" {
		return sites, false
	}
	// The path is ~/.trvl plus a fixed file name, never user input; Clean makes
	// that explicit to the reader and to gosec (G304).
	raw, err := os.ReadFile(filepath.Clean(path))
	if errors.Is(err, fs.ErrNotExist) {
		return sites, true
	}
	if err != nil {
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
	_ = atomicjson.Write(path, list)
}
