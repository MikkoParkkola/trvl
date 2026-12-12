package models

import (
	"fmt"
	"regexp"
	"strings"
	"time"
)

var iataRegex = regexp.MustCompile(`^[A-Z]{3}$`)

// ValidateIATA checks that code is a valid 3-letter uppercase IATA code.
func ValidateIATA(code string) error {
	if !iataRegex.MatchString(code) {
		return fmt.Errorf("invalid IATA code %q: must be exactly 3 uppercase letters (e.g. HEL, NRT)", code)
	}
	return nil
}

// ParseDate parses a YYYY-MM-DD string into a time.Time.
// It is a thin wrapper around time.Parse so callers don't need to repeat the
// format literal.
func ParseDate(s string) (time.Time, error) {
	return time.Parse("2006-01-02", s)
}

// ValidateDate checks that date is a valid YYYY-MM-DD string and is not in the past.
func ValidateDate(date string) error {
	return ValidateDateAt(date, time.Now())
}

// ValidateDateAt is ValidateDate against the given clock. A date is accepted
// when it is today or later anywhere on Earth: the earliest calendar date
// that exists right now is the date at UTC-12, so a user's local today passes
// whatever their zone, and a date already past everywhere does not. Both are
// ISO strings, so the comparison is a string comparison.
func ValidateDateAt(date string, now time.Time) error {
	if _, err := time.Parse("2006-01-02", date); err != nil {
		return fmt.Errorf("invalid date %q: expected YYYY-MM-DD format", date)
	}
	if date < earliestDate(now) {
		return fmt.Errorf("date %q is in the past", date)
	}
	return nil
}

// earliestDate is the earliest calendar date on Earth at now (UTC-12).
func earliestDate(now time.Time) string {
	return now.UTC().Add(-12 * time.Hour).Format("2006-01-02")
}

// ResolveDate turns the words "today" and "tomorrow" (any case, trimmed) into
// an ISO date in the zone of now, and returns anything else unchanged for the
// ordinary date check. Tomorrow is the next calendar day, so a clock change
// cannot skip or repeat a day. It is the only place that understands the words.
func ResolveDate(s string, now time.Time) string {
	y, m, d := now.Date()
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "today":
		return time.Date(y, m, d, 12, 0, 0, 0, now.Location()).Format("2006-01-02")
	case "tomorrow":
		return time.Date(y, m, d+1, 12, 0, 0, 0, now.Location()).Format("2006-01-02")
	}
	return s
}

// ISODateMarker is the text a date input's help or description carries. The CLI
// and the MCP server both find date inputs by it, and their drift tests check
// that every date-like input has it (MIK-11198).
const ISODateMarker = "YYYY-MM-DD"

// ResolveDateList resolves each sep-separated part of a value with ResolveDate,
// for inputs that pack several dates ("start,end"). Parts that are not words
// stay as typed, spaces included.
func ResolveDateList(s, sep string, now time.Time) string {
	parts := strings.Split(s, sep)
	for i, p := range parts {
		core := strings.TrimSpace(p)
		if r := ResolveDate(core, now); r != core {
			parts[i] = strings.Replace(p, core, r, 1) // keep the spaces around it
		}
	}
	return strings.Join(parts, sep)
}

// ValidateDateRange checks that from and to are valid, non-past dates and
// from <= to.
func ValidateDateRange(from, to string) error {
	return ValidateDateRangeAt(from, to, time.Now())
}

// ValidateDateRangeAt is ValidateDateRange against the given clock.
func ValidateDateRangeAt(from, to string, now time.Time) error {
	if err := ValidateDateAt(from, now); err != nil {
		return fmt.Errorf("invalid start date: %w", err)
	}
	if err := ValidateDateAt(to, now); err != nil {
		return fmt.Errorf("invalid end date: %w", err)
	}
	fromT, _ := time.Parse("2006-01-02", from)
	toT, _ := time.Parse("2006-01-02", to)
	if toT.Before(fromT) {
		return fmt.Errorf("end date %s is before start date %s", to, from)
	}
	return nil
}
