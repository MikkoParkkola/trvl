package flights

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"log/slog"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"testing"
	"time"

	"github.com/MikkoParkkola/trvl/internal/atomicjson"
	"github.com/MikkoParkkola/trvl/internal/batchexec"
	"github.com/MikkoParkkola/trvl/internal/logredact"
	"github.com/MikkoParkkola/trvl/internal/models"
)

// pageStoreTTL is how long the fares of a served page are reused. Google
// answered a second page 2.6 s after the first with its bot check (MIK-11488
// RT.7), so an answer already served is worth keeping; three hours covers
// re-filtering and repeating a search in one sitting, and is short enough that
// a fare is not shown as current after it has moved on.
const pageStoreTTL = 3 * time.Hour

// pageStoreMax bounds the folder; the oldest entries go first.
const pageStoreMax = 200

// pageStoreFormat is part of every key. Raise it when models.FlightResult's
// JSON changes meaning, so an upgraded trvl does not read older entries.
const pageStoreFormat = "1 "

// pageStoreName is what pageStoreKey makes; nothing else is ever deleted.
var pageStoreName = regexp.MustCompile(`^[0-9a-f]{64}\.json$`)

var (
	// pageStoreDir is ~/.trvl/cache/google-pages; tests replace it.
	pageStoreDir = defaultPageStoreDir
	pageStoreNow = time.Now
)

// defaultPageStoreDir is empty under go test (MIK-8095): without it, every
// existing test that counts pages would read what another test stored, and
// the run would write into the developer's real cache. A test of the store
// sets pageStoreDir itself.
func defaultPageStoreDir() string {
	if testing.Testing() {
		return ""
	}
	if base, err := os.UserHomeDir(); err == nil && base != "" {
		return filepath.Join(base, ".trvl", "cache", "google-pages")
	}
	return ""
}

// pairRows is one pair's fares of a list page (a map with array keys does not
// survive JSON).
type pairRows struct {
	From    string                `json:"from"`
	To      string                `json:"to"`
	Flights []models.FlightResult `json:"flights"`
}

// storedPage is everything kept of a served page: the fares parsed from it and
// the time. Never the page, a header, a cookie or any identifier.
type storedPage struct {
	RetrievedAt time.Time             `json:"retrieved_at"`
	Flights     []models.FlightResult `json:"flights,omitempty"` // a one-pair page
	Pairs       []pairRows            `json:"pairs,omitempty"`   // a list page
}

// pageStoreKey names the entry of one page request: the tfs value (trip type,
// legs, every airport, dates, cabin, passengers, stops) and the currency, so
// two different trips never share a file. kind keeps a one-pair page and a list
// page of the same address apart: their entries hold different fields.
func pageStoreKey(kind, pageURL string) string {
	var tfs, curr string
	if u, err := url.Parse(pageURL); err == nil {
		q := u.Query()
		tfs, curr = q.Get("tfs"), q.Get("curr")
	}
	sum := sha256.Sum256([]byte(pageStoreFormat + kind + "\x00" + tfs + "\x00" + curr))
	return hex.EncodeToString(sum[:]) + ".json"
}

// sweepPageStore deletes the entries past their time and returns the rest,
// oldest first. Temp files of an interrupted write are not entries.
func sweepPageStore(dir string, now time.Time) []os.DirEntry {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var live []os.DirEntry
	for _, e := range entries {
		if !e.Type().IsRegular() || !pageStoreName.MatchString(e.Name()) {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		if now.Sub(info.ModTime()) >= pageStoreTTL {
			_ = os.Remove(filepath.Join(dir, e.Name()))
			continue
		}
		live = append(live, e)
	}
	// The file's time is the page's (writeStoredPage sets it), so order by it.
	slices.SortStableFunc(live, func(a, b os.DirEntry) int {
		ai, _ := a.Info()
		bi, _ := b.Info()
		if ai == nil || bi == nil {
			return 0
		}
		return ai.ModTime().Compare(bi.ModTime())
	})
	return live
}

// readStoredPage returns the entry while it is under three hours old.
func readStoredPage(key string) (storedPage, bool) {
	dir := pageStoreDir()
	if dir == "" {
		return storedPage{}, false
	}
	now := pageStoreNow()
	sweepPageStore(dir, now)
	// #nosec G304 -- key is a hex digest from pageStoreKey, dir is the fixed cache folder
	b, err := os.ReadFile(filepath.Join(dir, key))
	if err != nil {
		return storedPage{}, false
	}
	var p storedPage
	if json.Unmarshal(b, &p) != nil {
		return storedPage{}, false
	}
	// A time ahead of the clock means the clock was set back: the age is not
	// known, so the entry is not used.
	if age := now.Sub(p.RetrievedAt); age < 0 || age >= pageStoreTTL {
		return storedPage{}, false
	}
	return p, true
}

// writeStoredPage keeps p, then sweeps and trims the folder. It runs under the
// Google lock (batchexec.PageAdmission), so the file is whole before another
// process is admitted. A failure leaves the search unharmed.
func writeStoredPage(key string, p storedPage) {
	dir := pageStoreDir()
	if dir == "" {
		return
	}
	path := filepath.Join(dir, key)
	if err := atomicjson.Write(path, p); err != nil {
		slog.Debug("google page store", "error", logredact.Err(err))
		return
	}
	_ = os.Chtimes(path, p.RetrievedAt, p.RetrievedAt)
	live := sweepPageStore(dir, pageStoreNow())
	for len(live) > pageStoreMax {
		_ = os.Remove(filepath.Join(dir, live[0].Name()))
		live = live[1:]
	}
}

// storedFor is the stored page for a search that may ask Google at all: a
// context with a grant and no nested mark (googleEligible), and not under the
// global --no-cache. Callers that may not ask (date-sweep days, the savings
// pass, legs) are not served: Google fares on some days of a ranking and not
// the others would change what it compares.
func storedFor(ctx context.Context, client *batchexec.Client, key string) (storedPage, bool) {
	if client.NoCache() || !googleEligible(ctx) {
		return storedPage{}, false
	}
	return readStoredPage(key)
}

// pageAdmission keeps a served page's fares, and re-checks the store once the
// request is admitted, so simultaneous identical searches spend one page.
// keep turns the page into what is stored, and says whether it should be (a
// page that fails its checks, or lists no fares, is not). After ErrPageHeld the
// returned entry is the one found, so it cannot expire before it is used.
func pageAdmission(client *batchexec.Client, key string, keep func(batchexec.FlightsPage) (storedPage, bool)) (batchexec.PageAdmission, *storedPage) {
	held := &storedPage{}
	if pageStoreDir() == "" {
		return batchexec.PageAdmission{}, held
	}
	return batchexec.PageAdmission{
		Held: func() bool {
			if client.NoCache() {
				return false
			}
			var ok bool
			*held, ok = readStoredPage(key)
			return ok
		},
		Kept: func(page batchexec.FlightsPage) {
			if p, ok := keep(page); ok {
				p.RetrievedAt = pageStoreNow()
				writeStoredPage(key, p)
			}
		},
	}, held
}

// retrievedAtText is a stored answer's time as the status field carries it.
func retrievedAtText(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339)
}

func pairsOf(rows map[[2]string][]models.FlightResult) []pairRows {
	var out []pairRows
	for k, fares := range rows {
		out = append(out, pairRows{From: k[0], To: k[1], Flights: fares})
	}
	return out
}

func pairsMap(pairs []pairRows) map[[2]string][]models.FlightResult {
	rows := make(map[[2]string][]models.FlightResult, len(pairs))
	for _, p := range pairs {
		rows[[2]string{p.From, p.To}] = p.Flights
	}
	return rows
}
