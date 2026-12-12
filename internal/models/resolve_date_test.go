package models

import (
	"testing"
	"time"
)

func mustLoc(t *testing.T, name string) *time.Location {
	t.Helper()
	loc, err := time.LoadLocation(name)
	if err != nil {
		t.Skipf("no tz database for %s: %v", name, err)
	}
	return loc
}

// MIK-11198: today and tomorrow resolve in the zone of the clock they are given,
// and nothing else is understood.
func TestResolveDateWords(t *testing.T) {
	la := mustLoc(t, "America/Los_Angeles")
	// 02:30 UTC on the 13th is 18:30 on the 12th in Los Angeles (UTC-8).
	now := time.Date(2026, 12, 13, 2, 30, 0, 0, time.UTC).In(la)
	for in, want := range map[string]string{
		"today":       "2026-12-12",
		"TODAY":       "2026-12-12",
		" Tomorrow ":  "2026-12-13",
		"2026-12-25":  "2026-12-25",
		"":            "",
		"next friday": "next friday",
		"yesterday":   "yesterday",
		"2026-13-45":  "2026-13-45",
		"today+3":     "today+3",
	} {
		if got := ResolveDate(in, now); got != want {
			t.Errorf("ResolveDate(%q) = %q, want %q", in, got, want)
		}
	}
}

// Tomorrow is the next calendar day even across a clock change.
func TestResolveDateTomorrowAcrossDST(t *testing.T) {
	ams := mustLoc(t, "Europe/Amsterdam")
	// 2027-03-28 is the spring-forward day in Amsterdam (23-hour day).
	now := time.Date(2027, 3, 28, 23, 30, 0, 0, ams)
	if got := ResolveDate("tomorrow", now); got != "2027-03-29" {
		t.Errorf("tomorrow on the spring-forward day = %q, want 2027-03-29", got)
	}
	now = time.Date(2027, 3, 27, 12, 0, 0, 0, ams)
	if got := ResolveDate("tomorrow", now); got != "2027-03-28" {
		t.Errorf("tomorrow the day before spring-forward = %q, want 2027-03-28", got)
	}
}

// The user's local today must pass validation everywhere on Earth, and a date
// that is past on every part of Earth must not.
func TestValidateDateAtAcceptsLocalToday(t *testing.T) {
	la := mustLoc(t, "America/Los_Angeles")
	// UTC-8 after 16:00 local: the UTC date has already moved on.
	now := time.Date(2026, 12, 13, 2, 30, 0, 0, time.UTC).In(la)
	if err := ValidateDateAt("2026-12-12", now); err != nil {
		t.Errorf("local today rejected for a UTC-8 user at 18:30: %v", err)
	}
	if err := ValidateDateAt(ResolveDate("today", now), now); err != nil {
		t.Errorf("resolved today rejected: %v", err)
	}
	if err := ValidateDateAt("2026-12-11", now); err == nil {
		t.Error("yesterday accepted for the UTC-8 user")
	}

	// UTC+10 early morning: the date is the 13th; the 12th is yesterday there but
	// is still today at UTC-12, so it passes; the 11th is past everywhere.
	syd := mustLoc(t, "Australia/Sydney")
	early := time.Date(2026, 12, 13, 7, 0, 0, 0, syd) // 20:00 UTC on the 12th, 08:00 at UTC-12
	if err := ValidateDateAt("2026-12-13", early); err != nil {
		t.Errorf("today rejected for a UTC+11 user: %v", err)
	}
	if err := ValidateDateAt("2026-12-11", early); err == nil {
		t.Error("a date past everywhere was accepted")
	}
	if err := ValidateDateAt("not a date", early); err == nil {
		t.Error("garbage accepted")
	}
}

func TestValidateDateRangeAtUsesOneClock(t *testing.T) {
	la := mustLoc(t, "America/Los_Angeles")
	now := time.Date(2026, 12, 13, 2, 30, 0, 0, time.UTC).In(la)
	if err := ValidateDateRangeAt("2026-12-12", "2026-12-14", now); err != nil {
		t.Errorf("range starting at local today rejected: %v", err)
	}
	if err := ValidateDateRangeAt("2026-12-14", "2026-12-12", now); err == nil {
		t.Error("an end before the start was accepted")
	}
}
