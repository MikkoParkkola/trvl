package destinations

import (
	"os"

	"github.com/MikkoParkkola/trvl/internal/nominatim"
)

// This file provides test-only helpers for overriding API URLs and clearing caches.
// The package uses unexported variables for URLs to allow test substitution.
//
// WARNING: These helpers mutate package-level variables and are NOT safe for use
// with t.Parallel(). Tests that call setTest*URL or clearAllCaches must NOT be
// marked parallel. The proper fix is dependency injection, but that refactor is
// out of scope for the current session.

// Mutable URL variables (package-level constants replaced with vars for testability).
var (
	openMeteoAPIURL      = openMeteoURL
	restCountriesAPIURL  = restCountriesURL
	nagerDateAPIURL      = nagerDateURL
	travelAdvisoryAPIURL = travelAdvisoryURL
	exchangeRateAPIURL   = exchangeRateURL
)

// setTestNominatimURL points the shared Nominatim setting at a test server (loopback allowed) and
// returns the previous value. The place cache lives in internal/nominatim and outlives the test, so
// tests that read a lookup answer use a place name no other test uses.
func setTestNominatimURL(url string) string {
	prev := os.Getenv(nominatim.EnvURL)
	_ = os.Setenv(nominatim.EnvURL, url)
	_ = os.Setenv("TRVL_ALLOW_LOCAL_PROVIDERS", "1")
	return prev
}

// setTestOpenMeteoURL overrides the Open-Meteo URL and returns the previous value.
func setTestOpenMeteoURL(url string) string {
	prev := openMeteoAPIURL
	openMeteoAPIURL = url
	return prev
}

// setTestRestCountriesURL overrides the REST Countries URL and returns the previous value.
func setTestRestCountriesURL(url string) string {
	prev := restCountriesAPIURL
	restCountriesAPIURL = url
	return prev
}

// setTestNagerDateURL overrides the Nager.Date URL and returns the previous value.
func setTestNagerDateURL(url string) string {
	prev := nagerDateAPIURL
	nagerDateAPIURL = url
	return prev
}

// setTestTravelAdvisoryURL overrides the travel-advisory.info URL and returns the previous value.
func setTestTravelAdvisoryURL(url string) string {
	prev := travelAdvisoryAPIURL
	travelAdvisoryAPIURL = url
	return prev
}

// setTestExchangeRateURL overrides the ExchangeRate URL and returns the previous value.
func setTestExchangeRateURL(url string) string {
	prev := exchangeRateAPIURL
	exchangeRateAPIURL = url
	return prev
}

// setTestWikivoyageURL overrides the Wikivoyage URL and returns the previous value.
func setTestWikivoyageURL(url string) string {
	prev := wikivoyageAPIURL
	wikivoyageAPIURL = url
	return prev
}

// setTestOverpassURL overrides the Overpass URL and returns the previous value.
func setTestOverpassURL(url string) string {
	prev := overpassAPIURL
	overpassAPIURL = url
	return prev
}

// setTestTicketmasterURL overrides the Ticketmaster URL and returns the previous value.
func setTestTicketmasterURL(url string) string {
	prev := ticketmasterAPIURL
	ticketmasterAPIURL = url
	return prev
}

// setTestFoursquareURL overrides the Foursquare URL and returns the previous value.
func setTestFoursquareURL(url string) string {
	prev := foursquareAPIURL
	foursquareAPIURL = url
	return prev
}

// setTestGeoapifyPlacesURL overrides the Geoapify Places URL and returns the previous value.
func setTestGeoapifyPlacesURL(url string) string {
	prev := geoapifyPlacesAPIURL
	geoapifyPlacesAPIURL = url
	return prev
}

// setTestOpenTripMapURL overrides the OpenTripMap URL and returns the previous value.
func setTestOpenTripMapURL(url string) string {
	prev := openTripMapAPIURL
	openTripMapAPIURL = url
	return prev
}

// clearAllCaches resets all in-memory caches for test isolation.
func clearAllCaches() {
	weatherCache.Lock()
	weatherCache.entries = make(map[string]weatherCacheEntry)
	weatherCache.Unlock()

	countryCache.Lock()
	countryCache.entries = make(map[string]countryCacheEntry)
	countryCache.Unlock()

	holidayCache.Lock()
	holidayCache.entries = make(map[string]holidayCacheEntry)
	holidayCache.Unlock()

	safetyCache.Lock()
	safetyCache.entries = make(map[string]safetyCacheEntry)
	safetyCache.Unlock()

	currencyCache.Lock()
	currencyCache.rates = make(map[string]float64)
	currencyCache.Unlock()

	wikivoyageCache.Lock()
	wikivoyageCache.entries = make(map[string]wikivoyageCacheEntry)
	wikivoyageCache.Unlock()

	osmCache.Lock()
	osmCache.entries = make(map[string]osmCacheEntry)
	osmCache.Unlock()

	eventsCache.Lock()
	eventsCache.entries = make(map[string]eventsCacheEntry)
	eventsCache.Unlock()

	foursquareCache.Lock()
	foursquareCache.entries = make(map[string]foursquareCacheEntry)
	foursquareCache.Unlock()

	geoapifyCache.Lock()
	geoapifyCache.entries = make(map[string]geoapifyCacheEntry)
	geoapifyCache.Unlock()

	attractionsCache.Lock()
	attractionsCache.entries = make(map[string]attractionsCacheEntry)
	attractionsCache.Unlock()

	mapsCache.Lock()
	mapsCache.entries = make(map[string]mapsCacheEntry)
	mapsCache.Unlock()
}
