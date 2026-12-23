package cookies

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"
)

// ===========================================================================
// OpenBrowserForAuth — edge cases for domain extraction
// ===========================================================================

func TestOpenBrowserForAuth_URLWithoutPath(t *testing.T) {
	origNow := browserAuthNow
	origStart := browserAuthStart
	now := time.Unix(1_700_000_000, 0)
	browserAuthNow = func() time.Time { return now }
	t.Cleanup(func() {
		browserAuthNow = origNow
		browserAuthStart = origStart
		browserAuthOpened.mu.Lock()
		delete(browserAuthOpened.domains, "nopath.example.com")
		browserAuthOpened.mu.Unlock()
	})

	browserAuthStart = func(name string, args ...string) error { return nil }

	// URL with scheme but no path.
	err := OpenBrowserForAuth("https://nopath.example.com")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	browserAuthOpened.mu.Lock()
	_, ok := browserAuthOpened.domains["nopath.example.com"]
	browserAuthOpened.mu.Unlock()
	if !ok {
		t.Error("expected cooldown recorded for 'nopath.example.com'")
	}
}

func TestOpenBrowserForAuth_EmptyURL(t *testing.T) {
	origNow := browserAuthNow
	origStart := browserAuthStart
	now := time.Unix(1_700_000_000, 0)
	browserAuthNow = func() time.Time { return now }
	t.Cleanup(func() {
		browserAuthNow = origNow
		browserAuthStart = origStart
		browserAuthOpened.mu.Lock()
		delete(browserAuthOpened.domains, "")
		browserAuthOpened.mu.Unlock()
	})

	browserAuthStart = func(name string, args ...string) error { return nil }

	// Empty URL: refused before anything is launched (only http and https
	// addresses with a host are opened).
	err := OpenBrowserForAuth("")
	if err == nil {
		t.Fatal("want an error for an empty address")
	}
}

func TestOpenBrowserForAuth_CooldownThenFailure(t *testing.T) {
	origNow := browserAuthNow
	origStart := browserAuthStart
	now := time.Unix(1_700_000_000, 0)
	browserAuthNow = func() time.Time { return now }
	t.Cleanup(func() {
		browserAuthNow = origNow
		browserAuthStart = origStart
		browserAuthOpened.mu.Lock()
		delete(browserAuthOpened.domains, "cf.example.com")
		browserAuthOpened.mu.Unlock()
	})

	calls := 0
	browserAuthStart = func(name string, args ...string) error {
		calls++
		return nil
	}

	// First call succeeds.
	if err := OpenBrowserForAuth("https://cf.example.com/login"); err != nil {
		t.Fatalf("first call: %v", err)
	}
	if calls != 1 {
		t.Fatalf("calls = %d, want 1", calls)
	}

	// Second call suppressed by cooldown.
	if err := OpenBrowserForAuth("https://cf.example.com/login"); err != nil {
		t.Fatalf("second call: %v", err)
	}
	if calls != 1 {
		t.Fatalf("calls after suppression = %d, want 1", calls)
	}

	// Advance past cooldown, but now launch fails.
	now = now.Add(25 * time.Hour)
	browserAuthStart = func(name string, args ...string) error {
		calls++
		return errors.New("browser not found")
	}

	err := OpenBrowserForAuth("https://cf.example.com/login")
	if err == nil {
		t.Fatal("expected error from failed launch after cooldown")
	}
	if calls != 2 {
		t.Fatalf("calls = %d, want 2", calls)
	}

	// Failed launch should NOT record cooldown, so next attempt tries again.
	browserAuthStart = func(name string, args ...string) error {
		calls++
		return nil
	}
	if err := OpenBrowserForAuth("https://cf.example.com/login"); err != nil {
		t.Fatalf("retry after failure: %v", err)
	}
	if calls != 3 {
		t.Fatalf("calls = %d, want 3", calls)
	}
}

// ===========================================================================
// IsCaptchaResponse — additional edge cases
// ===========================================================================

func TestIsCaptchaResponse_403NoCaptchaMarker(t *testing.T) {
	body := []byte(`{"error": "access denied", "reason": "rate limited"}`)
	isCaptcha, captchaURL := IsCaptchaResponse(403, body)
	if isCaptcha {
		t.Error("403 without captcha-delivery.com should not be detected as captcha")
	}
	if captchaURL != "" {
		t.Errorf("captchaURL should be empty, got %q", captchaURL)
	}
}

func TestIsCaptchaResponse_403CaptchaNoURLField(t *testing.T) {
	// Has captcha-delivery.com but no "url":"..." field.
	body := []byte(`{"blocked": true, "reason": "captcha-delivery.com challenge required"}`)
	isCaptcha, captchaURL := IsCaptchaResponse(403, body)
	if !isCaptcha {
		t.Error("expected captcha detected (has captcha-delivery.com)")
	}
	if captchaURL != "" {
		t.Errorf("captchaURL should be empty when no url field, got %q", captchaURL)
	}
}

func TestIsCaptchaResponse_403CaptchaWithEmptyURL(t *testing.T) {
	body := []byte(`captcha-delivery.com "url":""`)
	isCaptcha, captchaURL := IsCaptchaResponse(403, body)
	if !isCaptcha {
		t.Error("expected captcha detected")
	}
	// Empty URL between quotes -> end=0 -> won't match the end > 0 check.
	if captchaURL != "" {
		t.Errorf("captchaURL should be empty for empty url value, got %q", captchaURL)
	}
}

// ===========================================================================
// parseNetscapeCookies — additional edge cases
// ===========================================================================

func TestParseNetscapeCookies_EmptyNameSkipped(t *testing.T) {
	// Entry with empty name at index 5 should be skipped.
	data := ".example.com\tTRUE\t/\tFALSE\t0\t\tvalue_only\n"
	got := parseNetscapeCookies(data)
	if got != "" {
		t.Errorf("expected empty result for cookie with empty name, got %q", got)
	}
}

func TestParseNetscapeCookies_TooFewFields(t *testing.T) {
	// Only 6 fields (need 7).
	data := ".example.com\tTRUE\t/\tFALSE\t0\tname_only\n"
	got := parseNetscapeCookies(data)
	if got != "" {
		t.Errorf("expected empty result for line with only 6 fields, got %q", got)
	}
}

func TestParseNetscapeCookies_EmptyInput(t *testing.T) {
	got := parseNetscapeCookies("")
	if got != "" {
		t.Errorf("expected empty result for empty input, got %q", got)
	}
}

func TestParseNetscapeCookies_AllComments(t *testing.T) {
	data := "# Netscape HTTP Cookie File\n# This is a comment\n# Another comment\n"
	got := parseNetscapeCookies(data)
	if got != "" {
		t.Errorf("expected empty result for all-comments input, got %q", got)
	}
}

func TestParseNetscapeCookies_LargeNumberOfCookies(t *testing.T) {
	// Build 10 cookies.
	var data string
	for i := 0; i < 10; i++ {
		data += ".example.com\tTRUE\t/\tFALSE\t0\tcookie" + string(rune('A'+i)) + "\tvalue" + string(rune('0'+i)) + "\n"
	}
	got := parseNetscapeCookies(data)
	// Count "; " separators — 10 cookies produces 9 separators.
	sepCount := 0
	for i := 0; i < len(got)-1; i++ {
		if got[i] == ';' && got[i+1] == ' ' {
			sepCount++
		}
	}
	if sepCount != 9 {
		t.Errorf("expected 9 separators (10 cookies), got %d: %q", sepCount, got)
	}
}

// ===========================================================================
// ApplyCookies — exercises function with different request methods
// ===========================================================================

func TestApplyCookies_PostRequest(t *testing.T) {
	req, err := http.NewRequest(http.MethodPost, "https://example.invalid/api", nil)
	if err != nil {
		t.Fatal(err)
	}
	ApplyCookies(req, "example.invalid")
	// No panic is the main assertion; when nab is absent, Cookie header is not set.
}

func TestApplyCookies_EmptyDomain(t *testing.T) {
	req, err := http.NewRequest(http.MethodGet, "https://example.com/", nil)
	if err != nil {
		t.Fatal(err)
	}
	ApplyCookies(req, "")
	// Should not panic with empty domain.
}

// ===========================================================================
// BrowserCookies — exercises the full function
// ===========================================================================

func TestBrowserCookies_NonexistentDomainReturnsEmpty(t *testing.T) {
	got := BrowserCookies("this-domain-does-not-exist-anywhere.invalid")
	if got != "" {
		t.Errorf("expected empty for nonexistent domain, got %q", got)
	}
}

// ===========================================================================
// extractViaNab — exercises when nab is not available
// ===========================================================================

func TestExtractViaNab_NoNab(t *testing.T) {
	// When nab is not on PATH, extractViaNab returns "".
	got, _ := extractViaNab(context.Background(), "brave", "example.invalid")
	// Don't assert the value since it depends on whether nab is installed.
	// The main goal is ensuring no panic.
	_ = got
}

func TestExtractViaNab_EmptyDomain(t *testing.T) {
	got, _ := extractViaNab(context.Background(), "chrome", "")
	// With empty domain, should not panic.
	_ = got
}

func TestExtractViaNab_UnknownBrowser(t *testing.T) {
	got, _ := extractViaNab(context.Background(), "firefox", "example.com")
	// With unknown browser, nab may or may not support it.
	_ = got
}
