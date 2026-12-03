package providers

import (
	"context"
	"log/slog"
	"net/url"
	"time"

	"github.com/MikkoParkkola/trvl/internal/logredact"
	"github.com/MikkoParkkola/trvl/internal/models"
)

// pageQuery is one provider search request; cursor is empty for page one.
type pageQuery struct {
	location                    string
	lat, lon                    float64
	checkin, checkout, currency string
	guests                      int
	filters                     *HotelFilterParams
	cursor                      string
}

// followUpPageTimeout bounds each page after the first; followUpPageReserve is
// how much of the caller's deadline must remain before one starts. Hotel
// search gives every configured provider 10s in total and discards all of
// their results when that expires, so an extra page must never cost the
// pages already in hand.
const (
	followUpPageTimeout = 4 * time.Second
	followUpPageReserve = 6 * time.Second

	// Listing-page enrichment gets at most enrichmentTimeout and stops
	// enrichmentReserve before the caller's deadline.
	enrichmentTimeout = 3 * time.Second
	enrichmentReserve = 2 * time.Second
)

// searchProvider runs one provider search: page one, then as many further
// pages as the definition's cursors, its max_pages and the caller allow.
func (rt *Runtime) searchProvider(ctx context.Context, cfg *ProviderConfig, place string, centreLat, centreLon float64,
	checkIn, checkOut, cur string, people int, f *HotelFilterParams) ([]models.HotelResult, error) {
	q := pageQuery{location: place, lat: centreLat, lon: centreLon, checkin: checkIn, checkout: checkOut,
		currency: cur, guests: people, filters: f}
	hotels, cursors, pc, err := rt.searchProviderPage(ctx, cfg, q)
	if err != nil {
		return nil, err
	}
	// Page one may have reloaded an edited definition; later pages, the
	// page cap and enrichment follow the same one.
	if pc != nil && pc.config != nil {
		cfg = pc.config
	}

	maxPages := cfg.ResponseMapping.MaxPages
	if f != nil && f.MaxPages > 0 && f.MaxPages < maxPages {
		maxPages = f.MaxPages
	}
	seen := make(map[string]bool, len(hotels))
	for _, h := range hotels {
		seen[h.HotelID] = true
	}
	for page := 1; page < maxPages && page < len(cursors) && cursors[page] != ""; page++ {
		if deadline, ok := ctx.Deadline(); ok && time.Until(deadline) < followUpPageReserve {
			slog.Info("not fetching further pages: search budget nearly spent", "provider", cfg.ID, "pages", page)
			break
		}
		q.cursor = cursors[page]
		pageCtx, cancel := context.WithTimeout(ctx, followUpPageTimeout)
		more, _, _, err := rt.searchProviderPage(pageCtx, cfg, q)
		cancel()
		if err != nil {
			slog.Warn("later results page failed; keeping earlier pages",
				"provider", cfg.ID, "page", page+1, "error", logredact.Err(err))
			break
		}
		for _, h := range more {
			if h.HotelID != "" && seen[h.HotelID] {
				continue
			}
			seen[h.HotelID] = true
			hotels = append(hotels, h)
		}
	}

	// Airbnb search results carry no descriptions; each listing page does.
	// They are optional, so they only get time the caller can spare and
	// always leave enough to hand the listings back.
	if cfg.ID == "airbnb" && pc != nil {
		budget := enrichmentTimeout
		if deadline, ok := ctx.Deadline(); ok {
			budget = min(budget, time.Until(deadline)-enrichmentReserve)
		}
		if budget > 0 {
			enrichCtx, cancel := context.WithTimeout(ctx, budget)
			enrichAirbnbFromSearch(enrichCtx, pc, cfg.Endpoint, hotels)
			cancel()
		}
	}
	return hotels, nil
}

// enrichAirbnbFromSearch adds listing descriptions to Airbnb results. Each
// listing page fetch spends a token from the provider's own rate limiter,
// and is skipped when none is free, so enrichment never raises the request
// rate the definition promises. Pages are read from the search endpoint's
// origin, which is airbnb.com in production; the room URLs users see stay
// canonical.
func enrichAirbnbFromSearch(ctx context.Context, pc *providerClient, endpoint string, hotels []models.HotelResult) {
	origin, err := url.Parse(endpoint)
	if err != nil || pc.client == nil || pc.limiter == nil {
		return
	}
	var picked []int
	var copies []models.HotelResult
	for i, h := range hotels {
		if len(picked) == 3 {
			break
		}
		if h.Description != "" || h.HotelID == "" || !isDigits(h.HotelID) {
			continue
		}
		if !pc.limiter.Allow() {
			break
		}
		h.BookingURL = origin.Scheme + "://" + origin.Host + "/rooms/" + h.HotelID
		picked = append(picked, i)
		copies = append(copies, h)
	}
	if len(copies) == 0 {
		return
	}
	enrichAirbnbDescriptions(ctx, pc.client, copies)
	for j, i := range picked {
		hotels[i].Description = copies[j].Description
	}
}
