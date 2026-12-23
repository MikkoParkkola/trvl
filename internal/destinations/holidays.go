package destinations

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sync"
	"time"

	"github.com/MikkoParkkola/trvl/internal/models"
)

// nagerDateURL is version 4 of the Nager.Date holiday service (version 3 ends on 2027-01-31).
// The path is /{country}/{year}.
const nagerDateURL = "https://nagerholidays.com/api/v4/Holidays"

// holidayCache stores holiday lists keyed by "year/countryCode".
var holidayCache = struct {
	sync.RWMutex
	entries map[string]holidayCacheEntry
}{entries: make(map[string]holidayCacheEntry)}

type holidayCacheEntry struct {
	holidays []models.Holiday
	fetched  time.Time
}

const holidayCacheTTL = 24 * time.Hour

// nagerHoliday is the part of a version 4 holiday entry that trvl reads.
type nagerHoliday struct {
	Date         string   `json:"date"`
	Name         string   `json:"name"`
	HolidayTypes []string `json:"holidayTypes"`
}

// FetchHolidays retrieves public holidays for a country and year from the Nager.Date holiday service.
// If startDate and endDate are non-empty, results are filtered to that range.
func FetchHolidays(ctx context.Context, countryCode string, year int, startDate, endDate string) ([]models.Holiday, error) {
	if countryCode == "" {
		return nil, fmt.Errorf("empty country code")
	}

	key := fmt.Sprintf("%d/%s", year, countryCode)

	holidayCache.RLock()
	if entry, ok := holidayCache.entries[key]; ok && time.Since(entry.fetched) < holidayCacheTTL {
		holidayCache.RUnlock()
		return filterHolidays(entry.holidays, startDate, endDate), nil
	}
	holidayCache.RUnlock()

	apiURL := fmt.Sprintf("%s/%s/%d", nagerDateAPIURL, url.PathEscape(countryCode), year)

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, apiURL, nil)
	if err != nil {
		return nil, fmt.Errorf("create holidays request: %w", err)
	}
	req.Header.Set("User-Agent", "trvl/1.0 (destination holidays)")

	resp, err := destinationsClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("holidays request: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, fmt.Errorf("read holidays response: %w", err)
	}

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("holiday service returned status %d: %s", resp.StatusCode, string(body))
	}

	var nagerHolidays []nagerHoliday
	if err := json.Unmarshal(body, &nagerHolidays); err != nil {
		return nil, fmt.Errorf("parse holidays response: %w", err)
	}

	holidays := make([]models.Holiday, 0, len(nagerHolidays))
	for _, h := range nagerHolidays {
		hType := "public"
		if len(h.HolidayTypes) > 0 {
			hType = h.HolidayTypes[0]
		}
		holidays = append(holidays, models.Holiday{
			Date: h.Date,
			Name: h.Name,
			Type: hType,
		})
	}

	holidayCache.Lock()
	holidayCache.entries[key] = holidayCacheEntry{holidays: holidays, fetched: time.Now()}
	holidayCache.Unlock()

	return filterHolidays(holidays, startDate, endDate), nil
}

// HolidayWindowDays is how many days after departure a one-way trip lists
// holidays for. A one-way search has no stay, and two weeks covers a typical
// trip without listing the rest of the year.
const HolidayWindowDays = 14

// HolidayWindow is the span of days whose holidays a trip lists. With a return
// date it is [departure, return]. With an empty return date it is [departure,
// departure + HolidayWindowDays] and openEnded is true, so the caller can say
// so. With no dates at all it returns empty values and no error: no window, the
// whole list. A date that does not parse is an error, never a guessed window.
func HolidayWindow(checkIn, checkOut string) (start, end string, openEnded bool, err error) {
	if checkIn == "" && checkOut == "" {
		return "", "", false, nil
	}
	in, err := models.ParseDate(checkIn)
	if err != nil {
		return "", "", false, fmt.Errorf("departure date %q: %w", checkIn, err)
	}
	if checkOut == "" {
		return checkIn, in.AddDate(0, 0, HolidayWindowDays).Format("2006-01-02"), true, nil
	}
	if _, err := models.ParseDate(checkOut); err != nil {
		return "", "", false, fmt.Errorf("return date %q: %w", checkOut, err)
	}
	return checkIn, checkOut, false, nil
}

// FetchTripHolidays returns a country's public holidays inside the trip's
// HolidayWindow, fetching each calendar year the window touches (a trip over New
// Year needs two). With no dates it returns the current year's list.
func FetchTripHolidays(ctx context.Context, countryCode, checkIn, checkOut string) ([]models.Holiday, error) {
	start, end, _, err := HolidayWindow(checkIn, checkOut)
	if err != nil {
		return nil, err
	}
	if start == "" {
		return FetchHolidays(ctx, countryCode, time.Now().Year(), "", "")
	}
	first, _ := models.ParseDate(start)
	last, _ := models.ParseDate(end)
	var all []models.Holiday
	for year := first.Year(); year <= last.Year(); year++ {
		h, err := FetchHolidays(ctx, countryCode, year, checkIn, checkOut)
		if err != nil {
			return nil, err
		}
		all = append(all, h...)
	}
	return all, nil
}

// filterHolidays returns only the holidays inside the trip's HolidayWindow:
// all of them when the trip has no dates, none when a date is malformed.
func filterHolidays(holidays []models.Holiday, startDate, endDate string) []models.Holiday {
	startDate, endDate, _, err := HolidayWindow(startDate, endDate)
	if err != nil {
		return nil
	}
	if startDate == "" {
		return holidays
	}
	start, err1 := models.ParseDate(startDate)
	end, err2 := models.ParseDate(endDate)
	if err1 != nil || err2 != nil {
		return holidays
	}

	var filtered []models.Holiday
	for _, h := range holidays {
		t, err := models.ParseDate(h.Date)
		if err != nil {
			continue
		}
		if !t.Before(start) && !t.After(end) {
			filtered = append(filtered, h)
		}
	}
	return filtered
}
