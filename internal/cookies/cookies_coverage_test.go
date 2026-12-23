package cookies

import (
	"runtime"
	"testing"
	"time"
)

// ==========================================================================
// IsCaptchaResponse — exercising the URL extraction edge cases.
// ==========================================================================

func TestIsCaptchaResponse_URLExtractionEdgeCases(t *testing.T) {
	tests := []struct {
		name      string
		body      string
		wantCap   bool
		wantEmpty bool
	}{
		{
			name:      "marker present, no closing quote after start",
			body:      `captcha-delivery.com "url":"https://no-end-quote`,
			wantCap:   true,
			wantEmpty: true,
		},
		{
			name:      "marker present, empty url value",
			body:      `captcha-delivery.com "url":""`,
			wantCap:   true,
			wantEmpty: true,
		},
		{
			name:    "marker present, valid url",
			body:    `captcha-delivery.com "url":"https://captcha.test/solve"`,
			wantCap: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			isCaptcha, url := IsCaptchaResponse(403, []byte(tt.body))
			if isCaptcha != tt.wantCap {
				t.Errorf("isCaptcha = %v, want %v", isCaptcha, tt.wantCap)
			}
			if tt.wantEmpty && url != "" {
				t.Errorf("url = %q, want empty", url)
			}
			if !tt.wantEmpty && url == "" {
				t.Error("expected non-empty URL")
			}
		})
	}
}

// ==========================================================================
// OpenBrowserForAuth — cooldown exact boundary and domain-only URL.
// ==========================================================================

func TestOpenBrowserForAuth_CooldownExactBoundary(t *testing.T) {
	origNow := browserAuthNow
	origStart := browserAuthStart
	now := time.Unix(1_700_000_000, 0)
	browserAuthNow = func() time.Time { return now }
	t.Cleanup(func() {
		browserAuthNow = origNow
		browserAuthStart = origStart
		browserAuthOpened.mu.Lock()
		delete(browserAuthOpened.domains, "exact-boundary.test")
		browserAuthOpened.mu.Unlock()
	})

	calls := 0
	browserAuthStart = func(name string, args ...string) error {
		calls++
		return nil
	}

	if err := OpenBrowserForAuth("https://exact-boundary.test/page"); err != nil {
		t.Fatalf("first call: %v", err)
	}
	if calls != 1 {
		t.Fatalf("calls = %d, want 1", calls)
	}

	// Advance exactly to the cooldown duration boundary.
	// Sub(last) == browserAuthCooldown which is NOT < browserAuthCooldown.
	now = now.Add(browserAuthCooldown)
	if err := OpenBrowserForAuth("https://exact-boundary.test/page"); err != nil {
		t.Fatalf("boundary call: %v", err)
	}
	if calls != 2 {
		t.Fatalf("calls at exact boundary = %d, want 2 (cooldown expired)", calls)
	}
}

func TestOpenBrowserForAuth_DomainOnlyNoSlash(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("browser-opener command differs on Windows; tracked in #45")
	}
	origNow := browserAuthNow
	origStart := browserAuthStart
	now := time.Unix(1_700_000_000, 0)
	browserAuthNow = func() time.Time { return now }
	t.Cleanup(func() {
		browserAuthNow = origNow
		browserAuthStart = origStart
		browserAuthOpened.mu.Lock()
		delete(browserAuthOpened.domains, "domain-only.test")
		browserAuthOpened.mu.Unlock()
	})

	var capturedArgs []string
	browserAuthStart = func(name string, args ...string) error {
		capturedArgs = args
		return nil
	}

	url := "https://domain-only.test"
	if err := OpenBrowserForAuth(url); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(capturedArgs) == 0 || capturedArgs[len(capturedArgs)-1] != url {
		t.Errorf("expected URL %q in args, got %v", url, capturedArgs)
	}
}
