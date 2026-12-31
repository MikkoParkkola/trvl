package destinations

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/MikkoParkkola/trvl/internal/atomicjson"
	"github.com/MikkoParkkola/trvl/internal/models"
)

// travelAdvisoryURL is the US State Department's list of travel advisories, one entry per place.
const travelAdvisoryURL = "https://cadataapi.state.gov/api/TravelAdvisories"

const (
	safetySource      = "US State Department"
	safetyLevelMax    = 4
	safetyCacheTTL    = 24 * time.Hour
	safetyMinEntries  = 100 // the list has about 215; far fewer means its form changed
	safetyMaxResponse = 2 << 20
)

// safetyCache stores the whole list, keyed by country code.
var safetyCache = struct {
	sync.RWMutex
	entries map[string][]advisoryEntry
	fetched time.Time
}{}

// advisoryItem is the part of a list entry that trvl reads.
type advisoryItem struct {
	Title   string `json:"Title"` // "Germany - Level 2: Exercise Increased Caution"
	Link    string `json:"Link"`
	Updated string `json:"Updated"`
}

// advisoryEntry is the advice for one area; level 0 means its entry could not be read.
type advisoryEntry struct {
	area, advice, url string
	level             int
	updated           time.Time
}

var advisoryLevel = regexp.MustCompile(`^\s*Level ([1-4]):\s*(.+?)\s*$`)

// frenchWestIndies is the key of the group entry; it serves Guadeloupe and Martinique only when they
// have no entry of their own.
const frenchWestIndies = "French West Indies"

// advisoryNames maps the list's names that differ from those in countries.tsv.
var advisoryNames = map[string]string{
	"bonaire":                 "BQ",
	"burma":                   "MM",
	"cabo verde":              "CV",
	"côte d’ivoire":           "CI",
	"french saint martin":     "MF",
	"french west indies":      frenchWestIndies,
	"gaza":                    "PS",
	"kyrgyz republic":         "KG",
	"naoero":                  "NR",
	"republic of congo":       "CG",
	"saba and sint eustatius": "BQ",
	"saint barthelemy":        "BL",
	"west bank":               "PS",
}

// advisoryAreas counts the areas a country has in the list under names of their own.
var advisoryAreas = func() map[string]int {
	areas := make(map[string]int)
	for _, code := range advisoryNames {
		areas[code]++
	}
	return areas
}()

var countryCodeByName = func() map[string]string {
	byName := make(map[string]string, len(countries))
	for code, c := range countries {
		byName[strings.ToLower(c.Name)] = code
	}
	return byName
}()

// advisoryCountry finds the country code for a name in the list.
func advisoryCountry(name string) (code string, known bool) {
	name = strings.TrimSuffix(strings.TrimPrefix(strings.ToLower(name), "the "), " travel advisory")
	if code, known = countryCodeByName[name]; !known {
		code, known = advisoryNames[name]
	}
	return code, known
}

// advisoryFile is where the list is kept between runs: each command-line run is a new process, and
// the service refuses (429) after about five requests in a row. It is empty under go test, so that
// tests neither read nor write the developer's own copy.
var advisoryFile = func() string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" || testing.Testing() {
		return ""
	}
	return filepath.Join(home, ".trvl", "cache", "travel-advisories.json")
}

// readAdvisoryFile returns the kept list and the time it was fetched, while it is under a day old.
func readAdvisoryFile() (map[string][]advisoryEntry, time.Time) {
	path := advisoryFile()
	stat, err := os.Stat(path)
	if err != nil {
		return nil, time.Time{}
	}
	if age := time.Since(stat.ModTime()); age < 0 || age >= safetyCacheTTL {
		return nil, time.Time{}
	}
	body, err := os.ReadFile(path) // #nosec G304 -- a fixed file in trvl's own folder
	if err != nil {
		return nil, time.Time{}
	}
	list, err := parseAdvisories(body)
	if err != nil {
		return nil, time.Time{}
	}
	return list, stat.ModTime()
}

// writeAdvisoryFile keeps the fields trvl reads, a tenth of the answer.
func writeAdvisoryFile(body []byte) {
	path := advisoryFile()
	var items []advisoryItem
	if path == "" || json.Unmarshal(body, &items) != nil {
		return
	}
	err := os.MkdirAll(filepath.Dir(path), 0o700)
	if err == nil {
		err = atomicjson.Write(path, items)
	}
	if err != nil {
		slog.Warn("travel advisories not kept", "error", err)
	}
}

// parseAdvisories reads the list into advisories by country code. Entries for places trvl does not
// know are under the empty code.
func parseAdvisories(body []byte) (map[string][]advisoryEntry, error) {
	var items []advisoryItem
	if err := json.Unmarshal(body, &items); err != nil {
		return nil, fmt.Errorf("parse safety response: %w", err)
	}
	list := make(map[string][]advisoryEntry)
	for _, item := range items {
		area, rest, _ := strings.Cut(item.Title, " - ")
		e := advisoryEntry{area: strings.TrimSpace(area), url: item.Link}
		code, known := advisoryCountry(e.area)
		m := advisoryLevel.FindStringSubmatch(rest)
		updated, err := time.Parse(time.RFC3339, item.Updated)
		if err == nil {
			e.updated = updated
		}
		if m != nil && err == nil {
			e.level, _ = strconv.Atoi(m[1])
			e.advice = m[2]
		}
		if !known || e.level == 0 {
			slog.Warn("travel advisory not understood", "title", item.Title, "updated", item.Updated)
		}
		list[code] = addAdvisory(list[code], e)
	}
	good := 0
	for code, entries := range list {
		for _, e := range entries {
			if code != "" && e.level > 0 {
				good++
			}
		}
	}
	if good < safetyMinEntries {
		return nil, fmt.Errorf("the list of travel advisories has %d readable entries of %d", good, len(items))
	}
	for _, e := range list[frenchWestIndies] {
		e.advice = e.area + ": " + e.advice
		for _, code := range []string{"GP", "MQ"} {
			if len(list[code]) == 0 {
				list[code] = []advisoryEntry{e}
			}
		}
	}
	return list, nil
}

// addAdvisory adds an entry; of two for the same area the newer one stays. One without a date might
// be the newer one, so it stays too.
func addAdvisory(entries []advisoryEntry, e advisoryEntry) []advisoryEntry {
	for i := range entries {
		if entries[i].area == e.area {
			if old := entries[i].updated; !old.IsZero() && (e.updated.IsZero() || e.updated.After(old)) {
				entries[i] = e
			}
			return entries
		}
	}
	return append(entries, e)
}

// safetyFrom turns a country's advisories into one answer. Areas with different levels are listed
// without a level for the whole, because neither would be true for the other. When an entry for the
// country could not be read, or might be hidden under a name trvl does not know, that is an error:
// the answer could understate the risk.
func safetyFrom(list map[string][]advisoryEntry, code string) (models.SafetyInfo, error) {
	info := models.SafetyInfo{Source: safetySource}
	entries := list[code]
	if len(entries) == 0 {
		if len(list[""]) > 0 {
			return models.SafetyInfo{}, fmt.Errorf("no advice for %s, but some for the unknown place %q", code, list[""][0].area)
		}
		info.Advisory = "No advice published for this place."
		return info, nil
	}
	if len(entries) < advisoryAreas[code] {
		return models.SafetyInfo{}, fmt.Errorf("%s has advice for %d of its %d areas", code, len(entries), advisoryAreas[code])
	}
	first := entries[0]
	sameLevel := true
	areas := make([]string, 0, len(entries))
	for _, e := range entries {
		if e.level == 0 {
			return models.SafetyInfo{}, fmt.Errorf("the advice for %s could not be read", e.area)
		}
		sameLevel = sameLevel && e.level == first.level
		areas = append(areas, fmt.Sprintf("%s: Level %d - %s (updated %s, %s)", e.area, e.level, e.advice, e.updated.Format(time.DateOnly), e.url))
	}
	if sameLevel {
		info.Level, info.LevelMax = float64(first.level), safetyLevelMax
	}
	if len(entries) > 1 {
		info.Advisory = strings.Join(areas, "; ")
		return info, nil
	}
	info.Advisory, info.URL, info.LastUpdated = first.advice, first.url, first.updated.Format(time.DateOnly)
	return info, nil
}

// FetchSafety returns the US State Department's travel advice for a country. The list is asked for
// once and serves every country, and later runs of trvl, until it is a day old.
func FetchSafety(ctx context.Context, countryCode string) (models.SafetyInfo, error) {
	if countryCode == "" {
		return models.SafetyInfo{}, fmt.Errorf("empty country code")
	}
	countryCode = strings.ToUpper(countryCode)

	if list := keptAdvisories(); list != nil {
		return safetyFrom(list, countryCode)
	}
	// One caller asks; the others wait for its answer instead of using up the service's limit.
	select {
	case safetyFill <- struct{}{}:
		defer func() { <-safetyFill }()
	case <-ctx.Done():
		return models.SafetyInfo{}, fmt.Errorf("safety request: %w", ctx.Err())
	}
	if list := keptAdvisories(); list != nil {
		return safetyFrom(list, countryCode)
	}
	if list, fetched := readAdvisoryFile(); list != nil {
		keepAdvisories(list, fetched)
		return safetyFrom(list, countryCode)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, travelAdvisoryAPIURL, nil)
	if err != nil {
		return models.SafetyInfo{}, fmt.Errorf("create safety request: %w", err)
	}
	req.Header.Set("User-Agent", "trvl/1.0 (destination safety)")

	resp, err := destinationsClient.Do(req)
	if err != nil {
		return models.SafetyInfo{}, fmt.Errorf("safety request: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		return models.SafetyInfo{}, fmt.Errorf("travel advisories returned status %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, safetyMaxResponse))
	if err != nil {
		return models.SafetyInfo{}, fmt.Errorf("read safety response: %w", err)
	}
	list, err := parseAdvisories(body)
	if err != nil {
		return models.SafetyInfo{}, err
	}

	keepAdvisories(list, time.Now())
	writeAdvisoryFile(body)

	return safetyFrom(list, countryCode)
}

// safetyFill holds one token while the list is being fetched.
var safetyFill = make(chan struct{}, 1)

func keptAdvisories() map[string][]advisoryEntry {
	safetyCache.RLock()
	defer safetyCache.RUnlock()
	if time.Since(safetyCache.fetched) >= safetyCacheTTL {
		return nil
	}
	return safetyCache.entries
}

func keepAdvisories(list map[string][]advisoryEntry, fetched time.Time) {
	safetyCache.Lock()
	defer safetyCache.Unlock()
	safetyCache.entries, safetyCache.fetched = list, fetched
}
