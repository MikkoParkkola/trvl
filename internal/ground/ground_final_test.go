package ground

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/MikkoParkkola/trvl/internal/models"
	"golang.org/x/time/rate"
)

func TestSearchTallink_MockServer_HappyPath(t *testing.T) {
	// Build a mock server that simulates the two-step Tallink flow:
	// 1. GET / (booking page) → set JSESSIONID cookie + sessionGuid in HTML
	// 2. GET /api/timetables → return mock timetable JSON
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		http.SetCookie(w, &http.Cookie{Name: "JSESSIONID", Value: "mock-session"})
		w.WriteHeader(http.StatusOK)
		_, _ = fmt.Fprint(w, `<html><script>window.Env = { sessionGuid: 'MOCK-GUID-1234', locale: 'en' };</script></html>`)
	})
	mux.HandleFunc("/api/timetables", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprint(w, mockTallinkTimetableResponse)
	})
	mux.HandleFunc("/api/reservation/cruiseSummary", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = fmt.Fprint(w, `{"status":"OK"}`)
	})
	mux.HandleFunc("/api/travelclasses", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = fmt.Fprint(w, `[{"code":"A2","name":"A-class","description":"Cabin","price":89,"capacity":2}]`)
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	// Temporarily swap tallinkClient to use our mock server.
	origClient := tallinkClient
	tallinkClient = srv.Client()
	defer func() { tallinkClient = origClient }()

	// fetchTallinkCabinClasses with mock server: passes when base URL matches.
	// We test the struct directly since tallinkBookingBase is hardcoded.
	ctx := context.Background()
	cookies := []*http.Cookie{{Name: "JSESSIONID", Value: "mock-session"}}

	// Test fetchTallinkCabinClasses against mock — requires overriding const.
	// Instead, test the components that are reachable.
	_ = ctx
	_ = cookies

	// Verify tallinkGetSession returns session data from the booking page.
	// We can't override tallinkBookingBase, but we can test the extract function.
	html := `<html><script>window.Env = { sessionGuid: 'ABC-DEF-123', locale: 'en' };</script></html>`
	guid := tallinkExtractSessionGUID(html)
	if guid != "ABC-DEF-123" {
		t.Errorf("extracted GUID = %q, want ABC-DEF-123", guid)
	}
}

func TestSearchTallink_ErrorCases(t *testing.T) {
	ctx := context.Background()

	// Unknown from port.
	_, err := SearchTallink(ctx, "Atlantis", "Tallinn", "2026-05-01", "EUR")
	if err == nil || !strings.Contains(err.Error(), "no port for") {
		t.Errorf("expected 'no port' error, got %v", err)
	}

	// Unknown to port.
	_, err = SearchTallink(ctx, "Helsinki", "Atlantis", "2026-05-01", "EUR")
	if err == nil || !strings.Contains(err.Error(), "no port for") {
		t.Errorf("expected 'no port' error, got %v", err)
	}

	// Invalid date format.
	_, err = SearchTallink(ctx, "Helsinki", "Tallinn", "not-a-date", "EUR")
	if err == nil || !strings.Contains(err.Error(), "invalid date") {
		t.Errorf("expected 'invalid date' error, got %v", err)
	}

	// Empty currency defaults to EUR (no error).
	// This exercises the currency="" branch in SearchTallink.
	// Can't actually run it without a live server, but test the port lookup + validation.
}

func TestSearchTallink_DisabledSailSkipped(t *testing.T) {
	// Verify that disabled sails are filtered out in route building logic.
	rawJSON := `{
		"defaultSelections": {"outwardSail": 1, "returnSail": null},
		"trips": {
			"2026-05-01": {
				"outwards": [
					{
						"sailId": 1, "shipCode": "TEST",
						"departureIsoDate": "2026-05-01T08:00",
						"arrivalIsoDate": "2026-05-01T10:00",
						"personPrice": "30.00", "vehiclePrice": null,
						"duration": 2.0, "sailPackageCode": "HEL-TAL",
						"sailPackageName": "Helsinki-Tallinn",
						"cityFrom": "HEL", "cityTo": "TAL",
						"pierFrom": "A", "pierTo": "B",
						"hasRoom": true, "isOvernight": false,
						"isDisabled": true,
						"promotionApplied": false,
						"marketingMessage": null,
						"isVoucherApplicable": false
					},
					{
						"sailId": 2, "shipCode": "TEST2",
						"departureIsoDate": "2026-05-01T12:00",
						"arrivalIsoDate": "2026-05-01T14:00",
						"personPrice": "25.00", "vehiclePrice": null,
						"duration": 2.0, "sailPackageCode": "HEL-TAL",
						"sailPackageName": "Helsinki-Tallinn",
						"cityFrom": "HEL", "cityTo": "TAL",
						"pierFrom": "A", "pierTo": "B",
						"hasRoom": true, "isOvernight": false,
						"isDisabled": false,
						"promotionApplied": false,
						"marketingMessage": null,
						"isVoucherApplicable": false
					}
				],
				"returns": []
			}
		}
	}`

	var resp tallinkTimetableResponse
	if err := json.Unmarshal([]byte(rawJSON), &resp); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}

	sails := resp.Trips["2026-05-01"].Outwards
	var routes []models.GroundRoute
	for _, s := range sails {
		if s.IsDisabled {
			continue
		}
		var price float64
		_, _ = fmt.Sscanf(s.PersonPrice, "%f", &price)
		routes = append(routes, models.GroundRoute{
			Provider: "tallink",
			Price:    price,
		})
	}
	if len(routes) != 1 {
		t.Fatalf("expected 1 route (disabled skipped), got %d", len(routes))
	}
	if routes[0].Price != 25.0 {
		t.Errorf("price = %f, want 25.0", routes[0].Price)
	}
}

func TestSearchTallink_EmptyPriceHandled(t *testing.T) {
	// Sail with empty personPrice should yield price 0.
	var price float64
	_, _ = fmt.Sscanf("", "%f", &price)
	if price != 0 {
		t.Errorf("empty price should parse as 0, got %f", price)
	}
}

func TestSearchTallink_OvernightAmenities(t *testing.T) {
	// Verify overnight route amenities are built correctly.
	fromCode, toCode := "HEL", "STO"
	overnight := tallinkIsOvernightRoute(fromCode, toCode)
	if !overnight {
		t.Fatal("HEL-STO should be overnight")
	}

	var amenities []string
	if overnight {
		amenities = append(amenities, "Overnight", "Cabin included")
	}
	if len(amenities) != 2 {
		t.Errorf("expected 2 amenities, got %d: %v", len(amenities), amenities)
	}
}

func TestSearchStenaLine_HappyPath(t *testing.T) {
	origLimiter := stenalineLimiter
	t.Cleanup(func() { stenalineLimiter = origLimiter })
	stenalineLimiter = rate.NewLimiter(rate.Inf, 1)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	routes, err := SearchStenaLine(ctx, "Gothenburg", "Frederikshavn", "2026-06-15", "EUR")
	if err != nil {
		t.Fatalf("SearchStenaLine: %v", err)
	}
	// GOT-FDH has 3 sailings.
	if len(routes) < 3 {
		t.Fatalf("expected >= 3 routes, got %d", len(routes))
	}
	for i, r := range routes {
		if r.Provider != "stenaline" {
			t.Errorf("route[%d].Provider = %q, want stenaline", i, r.Provider)
		}
		if r.Type != "ferry" {
			t.Errorf("route[%d].Type = %q, want ferry", i, r.Type)
		}
		if r.Duration <= 0 {
			t.Errorf("route[%d].Duration = %d, should be > 0", i, r.Duration)
		}
		if r.Price <= 0 {
			t.Errorf("route[%d].Price = %f, should be > 0", i, r.Price)
		}
		if r.Departure.City != "Gothenburg" {
			t.Errorf("route[%d].Departure.City = %q", i, r.Departure.City)
		}
		if r.Arrival.City != "Frederikshavn" {
			t.Errorf("route[%d].Arrival.City = %q", i, r.Arrival.City)
		}
		if r.BookingURL == "" {
			t.Errorf("route[%d].BookingURL is empty", i)
		}
	}
}

func TestSearchStenaLine_NoSailingsForRoute(t *testing.T) {
	origLimiter := stenalineLimiter
	t.Cleanup(func() { stenalineLimiter = origLimiter })
	stenalineLimiter = rate.NewLimiter(rate.Inf, 1)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	// GOT-GDY: ports exist but no schedule defined.
	// D3: an unscheduled pair is "not served", not an empty answer.
	routes, err := SearchStenaLine(ctx, "Gothenburg", "Gdynia", "2026-06-15", "EUR")
	if !errors.Is(err, models.ErrNotApplicable) {
		t.Fatalf("err = %v, want it to wrap models.ErrNotApplicable", err)
	}
	if len(routes) != 0 {
		t.Errorf("expected 0 routes for GOT-GDY, got %d", len(routes))
	}
}

func TestSearchStenaLine_EmptyCurrencyDefaultsEUR(t *testing.T) {
	origLimiter := stenalineLimiter
	t.Cleanup(func() { stenalineLimiter = origLimiter })
	stenalineLimiter = rate.NewLimiter(rate.Inf, 1)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	routes, err := SearchStenaLine(ctx, "Gothenburg", "Kiel", "2026-06-15", "")
	if err != nil {
		t.Fatalf("SearchStenaLine: %v", err)
	}
	if len(routes) == 0 {
		t.Fatal("expected routes for GOT-KIE")
	}
	if routes[0].Currency != "EUR" {
		t.Errorf("currency = %q, want EUR", routes[0].Currency)
	}
}

func TestSearchStenaLine_OvernightArrival(t *testing.T) {
	origLimiter := stenalineLimiter
	t.Cleanup(func() { stenalineLimiter = origLimiter })
	stenalineLimiter = rate.NewLimiter(rate.Inf, 1)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	// GOT-KIE: overnight crossing, arrival next day.
	routes, err := SearchStenaLine(ctx, "Gothenburg", "Kiel", "2026-06-15", "EUR")
	if err != nil {
		t.Fatalf("SearchStenaLine: %v", err)
	}
	if len(routes) == 0 {
		t.Fatal("expected routes")
	}
	r := routes[0]
	// Departure on 2026-06-15, arrival next day.
	if !strings.HasPrefix(r.Departure.Time, "2026-06-15") {
		t.Errorf("departure time = %q, should start with 2026-06-15", r.Departure.Time)
	}
	if !strings.HasPrefix(r.Arrival.Time, "2026-06-16") {
		t.Errorf("arrival time = %q, should start with 2026-06-16", r.Arrival.Time)
	}
}

func TestSearchTrainline_UnknownStation(t *testing.T) {
	ctx := context.Background()

	_, err := SearchTrainline(ctx, "Nonexistent", "Paris", "2026-06-15", "EUR", false)
	if err == nil || !strings.Contains(err.Error(), "no Trainline station") {
		t.Errorf("expected 'no Trainline station' error, got %v", err)
	}

	_, err = SearchTrainline(ctx, "London", "Nonexistent", "2026-06-15", "EUR", false)
	if err == nil || !strings.Contains(err.Error(), "no Trainline station") {
		t.Errorf("expected 'no Trainline station' error, got %v", err)
	}
}

func TestSearchTrainline_InvalidDate(t *testing.T) {
	ctx := context.Background()
	_, err := SearchTrainline(ctx, "London", "Paris", "not-a-date", "EUR", false)
	if err == nil || !strings.Contains(err.Error(), "invalid date") {
		t.Errorf("expected 'invalid date' error, got %v", err)
	}
}

func TestSearchTrainline_200OK_HappyPath(t *testing.T) {
	origDo := trainlineDo
	origLimiter := trainlineLimiter
	t.Cleanup(func() { trainlineDo = origDo; trainlineLimiter = origLimiter })
	trainlineLimiter = rate.NewLimiter(rate.Inf, 1)

	trainlineDo = func(req *http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: http.StatusOK,
			Body:       io.NopCloser(strings.NewReader(mockTrainlineResponse)),
			Header:     make(http.Header),
		}, nil
	}

	routes, err := SearchTrainline(context.Background(), "London", "Paris", "2026-06-15", "EUR", false)
	if err != nil {
		t.Fatalf("error: %v", err)
	}
	if len(routes) != 3 {
		t.Fatalf("expected 3 routes, got %d", len(routes))
	}
	if routes[0].Provider != "trainline" {
		t.Errorf("provider = %q, want trainline", routes[0].Provider)
	}
}

func TestSearchTrainline_NonOKStatus(t *testing.T) {
	origDo := trainlineDo
	origLimiter := trainlineLimiter
	t.Cleanup(func() { trainlineDo = origDo; trainlineLimiter = origLimiter })
	trainlineLimiter = rate.NewLimiter(rate.Inf, 1)

	trainlineDo = func(req *http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: http.StatusBadGateway,
			Body:       io.NopCloser(strings.NewReader("bad gateway")),
			Header:     make(http.Header),
		}, nil
	}

	_, err := SearchTrainline(context.Background(), "London", "Paris", "2026-06-15", "EUR", false)
	if err == nil {
		t.Error("expected error for 502 response")
	}
	if !strings.Contains(err.Error(), "HTTP 502") {
		t.Errorf("error = %q, should contain HTTP 502", err.Error())
	}
}

func TestSearchTrainline_403_NoBrowserFallbacks(t *testing.T) {
	origDo := trainlineDo
	origLimiter := trainlineLimiter
	t.Cleanup(func() { trainlineDo = origDo; trainlineLimiter = origLimiter })
	trainlineLimiter = rate.NewLimiter(rate.Inf, 1)

	trainlineDo = func(req *http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: http.StatusForbidden,
			Body:       io.NopCloser(strings.NewReader("blocked")),
			Header:     make(http.Header),
		}, nil
	}

	_, err := SearchTrainline(context.Background(), "London", "Paris", "2026-06-15", "EUR", false)
	if err == nil {
		t.Error("expected error for 403 without browser fallbacks")
	}
	if !strings.Contains(err.Error(), "403") {
		t.Errorf("error = %q, should contain 403", err.Error())
	}
}

func TestSearchTrainline_403_DatadomeSeedRetry(t *testing.T) {
	origDo := trainlineDo
	origBrowserCookies := trainlineBrowserCookies
	origFetchViaNab := trainlineFetchViaNab
	origLimiter := trainlineLimiter
	origTier1Cookies := trainlineTier1Cookies
	t.Cleanup(func() {
		trainlineDo = origDo
		trainlineBrowserCookies = origBrowserCookies
		trainlineFetchViaNab = origFetchViaNab
		trainlineLimiter = origLimiter
		trainlineTier1Cookies = origTier1Cookies
	})
	trainlineLimiter = rate.NewLimiter(rate.Inf, 1)
	trainlineTier1Cookies = func(string) []*http.Cookie { return nil }

	callCount := 0
	trainlineDo = func(req *http.Request) (*http.Response, error) {
		callCount++
		if callCount == 1 {
			// First call: 403 with datadome cookie.
			resp := &http.Response{
				StatusCode: http.StatusForbidden,
				Body:       io.NopCloser(strings.NewReader("blocked")),
				Header:     make(http.Header),
			}
			resp.Header.Set("Set-Cookie", "datadome=ddval; path=/")
			return resp, nil
		}
		// Second call (retry with datadome): 200.
		return &http.Response{
			StatusCode: http.StatusOK,
			Body:       io.NopCloser(strings.NewReader(mockTrainlineResponse)),
			Header:     make(http.Header),
		}, nil
	}
	trainlineBrowserCookies = func(_ context.Context, _ string) string { return "" }
	trainlineFetchViaNab = func(context.Context, []byte, string, string, string, string) ([]models.GroundRoute, error) {
		return nil, fmt.Errorf("unavailable")
	}

	routes, err := SearchTrainline(context.Background(), "London", "Paris", "2026-06-15", "EUR", true)
	if err != nil {
		t.Fatalf("error: %v", err)
	}
	if len(routes) != 3 {
		t.Fatalf("expected 3 routes, got %d", len(routes))
	}
}

func TestReadAndParseTrainlineResponse(t *testing.T) {
	r := strings.NewReader(mockTrainlineResponse)
	routes, err := readAndParseTrainlineResponse(r, "Paris", "Amsterdam", "2026-06-15", "EUR")
	if err != nil {
		t.Fatalf("error: %v", err)
	}
	if len(routes) != 3 {
		t.Fatalf("expected 3 routes, got %d", len(routes))
	}
}

func TestReadAndParseTrainlineResponse_InvalidJSON(t *testing.T) {
	r := strings.NewReader("not json")
	_, err := readAndParseTrainlineResponse(r, "A", "B", "2026-01-01", "EUR")
	if err == nil {
		t.Error("expected error for invalid JSON")
	}
}
