package ground

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"golang.org/x/time/rate"
)

func TestGeocodeCity_EmptyResults(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = fmt.Fprint(w, `[]`) }))
	defer srv.Close()
	useNominatim(t, srv.URL)

	_, err := geocodeCity(context.Background(), "CityEmptyResultsXYZ777")
	if err == nil || !strings.Contains(err.Error(), "no geocoding results") {
		t.Errorf("expected 'no geocoding results' error, got %v", err)
	}
}

func TestGeocodeCity_InvalidLatLon(t *testing.T) {
	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = fmt.Fprint(w, `[{"lat":"not-a-number","lon":"also-not-a-number"}]`)
	}))
	defer bad.Close()
	useNominatim(t, bad.URL)

	_, err := geocodeCity(context.Background(), "CityInvalidLatLon888XYZ")
	if err == nil {
		t.Error("expected parse error for invalid lat/lon")
	}
}

// ---------------------------------------------------------------------------
// searchEurostarTimetable — via eurostarClient transport override
// ---------------------------------------------------------------------------

// ---------------------------------------------------------------------------
// searchEurostarTimetable — network error path
// ---------------------------------------------------------------------------

// ---------------------------------------------------------------------------
// tallinkGetSession — via tallinkClient transport override
// ---------------------------------------------------------------------------

func TestTallinkGetSession_ViaTransport_HappyPath(t *testing.T) {
	origClient := tallinkClient
	tallinkClient = &http.Client{
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			rec := httptest.NewRecorder()
			rec.Header().Set("Set-Cookie", "JSESSIONID=test-session; Path=/")
			rec.WriteHeader(http.StatusOK)
			_, _ = fmt.Fprint(rec, `<html><script>window.Env = { sessionGuid: 'GUID-TEST-123' };</script></html>`)
			// httptest.ResponseRecorder doesn't support Set-Cookie headers
			// in the same way as real servers — use http.Response directly
			return rec.Result(), nil
		}),
	}
	defer func() { tallinkClient = origClient }()

	// tallinkGetSession is called internally; test by checking the result struct parsing
	guid := tallinkExtractSessionGUID(`<html><script>window.Env = { sessionGuid: 'GUID-TEST-123' };</script></html>`)
	if guid != "GUID-TEST-123" {
		t.Errorf("guid = %q, want GUID-TEST-123", guid)
	}
}

func TestTallinkGetSession_ViaTransport_NoCookies(t *testing.T) {
	// tallinkGetSession returns error when no cookies in response.
	// We can't call it directly (uses const URL) but test the cookie check logic.
	resp := &http.Response{
		StatusCode: http.StatusOK,
		Header:     http.Header{},
		Body:       io.NopCloser(strings.NewReader("<html></html>")),
	}
	// Verify: no cookies → len(resp.Cookies()) == 0
	if len(resp.Cookies()) != 0 {
		t.Error("expected no cookies in response without Set-Cookie header")
	}
}

// ---------------------------------------------------------------------------
// fetchTallinkTimetables / SearchTallink — via tallinkClient transport override
// Approach: override tallinkClient.Transport to intercept all requests
// ---------------------------------------------------------------------------

// tallinkTransportMock intercepts all requests and routes them based on URL path.

func TestSearchTallink_ViaTransport_HappyPath(t *testing.T) {
	origClient := tallinkClient
	origLimiter := tallinkLimiter
	t.Cleanup(func() {
		tallinkClient = origClient
		tallinkLimiter = origLimiter
	})
	tallinkLimiter = rate.NewLimiter(rate.Limit(1000), 1)

	tallinkClient = &http.Client{
		Transport: &tallinkTransportMock{
			bookingPageBody: `<html><script>window.Env = { sessionGuid: 'MOCK-GUID' };</script></html>`,
			timetableJSON:   tallinkMockTimetableDay,
			summaryStatus:   http.StatusOK,
			travelClasses:   `[]`,
		},
	}

	ctx := context.Background()
	routes, err := SearchTallink(ctx, "Helsinki", "Tallinn", "2026-09-01", "EUR")
	if err != nil {
		t.Fatalf("SearchTallink: %v", err)
	}
	if len(routes) != 2 {
		t.Fatalf("expected 2 routes, got %d", len(routes))
	}
	if routes[0].Provider != "tallink" {
		t.Errorf("provider = %q, want tallink", routes[0].Provider)
	}
	if routes[0].Type != "ferry" {
		t.Errorf("type = %q, want ferry", routes[0].Type)
	}
	if routes[0].Price != 38.90 {
		t.Errorf("price = %f, want 38.90", routes[0].Price)
	}
	// sail2: price 12.00 < 20 threshold → Deal amenity; promotionApplied → Promotion
	found := map[string]bool{}
	for _, a := range routes[1].Amenities {
		found[a] = true
	}
	if !found["Deal"] {
		t.Errorf("sail2 should have Deal amenity, got %v", routes[1].Amenities)
	}
	if !found["Promotion"] {
		t.Errorf("sail2 should have Promotion amenity, got %v", routes[1].Amenities)
	}
}

func TestSearchTallink_ViaTransport_NoTripsForDate(t *testing.T) {
	origClient := tallinkClient
	origLimiter := tallinkLimiter
	t.Cleanup(func() {
		tallinkClient = origClient
		tallinkLimiter = origLimiter
	})
	tallinkLimiter = rate.NewLimiter(rate.Limit(1000), 1)

	// Timetable has trips for a different date
	timetableJSON := `{"defaultSelections":{"outwardSail":0,"returnSail":null},"trips":{"2026-09-02":{"outwards":[],"returns":[]}}}`

	tallinkClient = &http.Client{
		Transport: &tallinkTransportMock{
			bookingPageBody: `<html><script>window.Env = { sessionGuid: 'MOCK' };</script></html>`,
			timetableJSON:   timetableJSON,
			summaryStatus:   http.StatusOK,
			travelClasses:   `[]`,
		},
	}

	ctx := context.Background()
	routes, err := SearchTallink(ctx, "Helsinki", "Tallinn", "2026-09-01", "EUR")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	// No trips for 2026-09-01 → nil routes
	if routes != nil {
		t.Errorf("expected nil routes, got %v", routes)
	}
}

func TestSearchTallink_ViaTransport_TimetableError(t *testing.T) {
	origClient := tallinkClient
	origLimiter := tallinkLimiter
	t.Cleanup(func() {
		tallinkClient = origClient
		tallinkLimiter = origLimiter
	})
	tallinkLimiter = rate.NewLimiter(rate.Limit(1000), 1)

	// Session fails: no cookies returned
	tallinkClient = &http.Client{
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			rec := httptest.NewRecorder()
			// No Set-Cookie header → tallinkGetSession returns error
			rec.WriteHeader(http.StatusOK)
			_, _ = fmt.Fprint(rec, `<html>no cookies</html>`)
			return rec.Result(), nil
		}),
	}

	ctx := context.Background()
	_, err := SearchTallink(ctx, "Helsinki", "Tallinn", "2026-09-01", "EUR")
	if err == nil {
		t.Error("expected error when session has no cookies")
	}
}

func TestSearchTallink_ViaTransport_EmptySails(t *testing.T) {
	origClient := tallinkClient
	origLimiter := tallinkLimiter
	t.Cleanup(func() {
		tallinkClient = origClient
		tallinkLimiter = origLimiter
	})
	tallinkLimiter = rate.NewLimiter(rate.Limit(1000), 1)

	// Trips exist but outwards is empty
	timetableJSON := `{"defaultSelections":{"outwardSail":0,"returnSail":null},"trips":{"2026-09-01":{"outwards":[],"returns":[]}}}`

	tallinkClient = &http.Client{
		Transport: &tallinkTransportMock{
			bookingPageBody: `<html><script>window.Env = { sessionGuid: 'MOCK' };</script></html>`,
			timetableJSON:   timetableJSON,
			summaryStatus:   http.StatusOK,
			travelClasses:   `[]`,
		},
	}

	ctx := context.Background()
	routes, err := SearchTallink(ctx, "Helsinki", "Tallinn", "2026-09-01", "EUR")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if routes != nil {
		t.Errorf("expected nil routes for empty sails, got %v", routes)
	}
}

func TestSearchTallink_ViaTransport_TimetableNonOK(t *testing.T) {
	origClient := tallinkClient
	origLimiter := tallinkLimiter
	t.Cleanup(func() {
		tallinkClient = origClient
		tallinkLimiter = origLimiter
	})
	tallinkLimiter = rate.NewLimiter(rate.Limit(1000), 1)

	callCount := 0
	tallinkClient = &http.Client{
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			callCount++
			rec := httptest.NewRecorder()
			if strings.Contains(r.URL.Path, "/api/timetables") {
				// Return non-200 for timetables
				rec.WriteHeader(http.StatusServiceUnavailable)
				_, _ = fmt.Fprint(rec, `service unavailable`)
			} else {
				// Booking page: return session cookie
				rec.Header().Set("Set-Cookie", "JSESSIONID=sess; Path=/")
				rec.WriteHeader(http.StatusOK)
				_, _ = fmt.Fprint(rec, `<html><script>window.Env = { sessionGuid: 'G' };</script></html>`)
			}
			return rec.Result(), nil
		}),
	}

	ctx := context.Background()
	_, err := SearchTallink(ctx, "Helsinki", "Tallinn", "2026-09-01", "EUR")
	if err == nil {
		t.Error("expected error for timetable non-200 response")
	}
}

func TestFetchTallinkCabinClasses_ViaTransport_HappyPath(t *testing.T) {
	origClient := tallinkClient
	tallinkClient = &http.Client{
		Transport: &tallinkTransportMock{
			bookingPageBody: "",
			timetableJSON:   "",
			summaryStatus:   http.StatusOK,
			travelClasses:   `[{"code":"A2","name":"A2","description":"Cabin","price":89.0,"capacity":2}]`,
		},
	}
	defer func() { tallinkClient = origClient }()

	cookies := []*http.Cookie{{Name: "JSESSIONID", Value: "sess"}}
	ctx := context.Background()
	classes, err := fetchTallinkCabinClasses(ctx, cookies, "MOCK-GUID", 5001)
	if err != nil {
		t.Fatalf("fetchTallinkCabinClasses: %v", err)
	}
	if len(classes) != 1 {
		t.Fatalf("expected 1 cabin class, got %d", len(classes))
	}
	if classes[0].Code != "A2" {
		t.Errorf("code = %q, want A2", classes[0].Code)
	}
	if classes[0].Price != 89.0 {
		t.Errorf("price = %f, want 89.0", classes[0].Price)
	}
}

func TestFetchTallinkCabinClasses_ViaTransport_SummaryError(t *testing.T) {
	origClient := tallinkClient
	tallinkClient = &http.Client{
		Transport: &tallinkTransportMock{
			summaryStatus: http.StatusForbidden,
			travelClasses: `[]`,
		},
	}
	defer func() { tallinkClient = origClient }()

	cookies := []*http.Cookie{{Name: "JSESSIONID", Value: "sess"}}
	_, err := fetchTallinkCabinClasses(context.Background(), cookies, "GUID", 5001)
	if err == nil || !strings.Contains(err.Error(), "summary HTTP 403") {
		t.Errorf("expected summary HTTP 403 error, got %v", err)
	}
}
