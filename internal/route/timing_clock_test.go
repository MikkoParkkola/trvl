package route

import (
	"testing"
	"time"
)

// Two zoned times subtract as instants; when either side lacks an offset the
// clock readings are compared; unreadable input reports not-ok (#816).
func TestClockGap(t *testing.T) {
	cases := []struct {
		a, b string
		want time.Duration
		ok   bool
	}{
		{"2026-12-17T08:00:00+01:00", "2026-12-17T08:30:00+00:00", 90 * time.Minute, true},
		{"2026-12-17T08:00:00+01:00", "2026-12-17T08:30:00", 30 * time.Minute, true},
		{"garbage", "2026-12-17T08:30:00", 0, false},
		{"2026-12-17T08:00:00", "garbage", 0, false},
	}
	for _, c := range cases {
		got, ok := clockGap(c.a, c.b)
		if got != c.want || ok != c.ok {
			t.Errorf("clockGap(%q, %q) = %v, %v; want %v, %v", c.a, c.b, got, ok, c.want, c.ok)
		}
	}
}

func TestConstraintBeforeAfter(t *testing.T) {
	zoned, okZ := parseConstraintTime("", "2026-12-17T09:00:00+01:00")
	local, okL := parseConstraintTime("2026-12-17", "09:00")
	if !okZ || !okL {
		t.Fatalf("bounds did not parse: zoned %v, local %v", okZ, okL)
	}

	// 08:30 UTC is 09:30 in Vienna: after a zoned 09:00+01:00 bound.
	if before, ok := zoned.before("2026-12-17T08:30:00Z"); !ok || before {
		t.Errorf("zoned before = %v, %v; want false, true", before, ok)
	}
	if after, ok := zoned.after("2026-12-17T08:30:00Z"); !ok || !after {
		t.Errorf("zoned after = %v, %v; want true, true", after, ok)
	}
	// A local bound compares the clock: 08:30 on any offset is before 09:00.
	if before, ok := local.before("2026-12-17T08:30:00Z"); !ok || !before {
		t.Errorf("local before = %v, %v; want true, true", before, ok)
	}
	if after, ok := local.after("2026-12-17T08:30:00Z"); !ok || after {
		t.Errorf("local after = %v, %v; want false, true", after, ok)
	}
	if _, ok := local.before("garbage"); ok {
		t.Error("before(garbage) ok; want not-ok")
	}
	if _, ok := local.after("garbage"); ok {
		t.Error("after(garbage) ok; want not-ok")
	}
}

func TestParseConstraintTimeRejects(t *testing.T) {
	for _, c := range [][2]string{{"", ""}, {"not-a-date", "09:00"}, {"2026-12-17", "nine"}} {
		if _, ok := parseConstraintTime(c[0], c[1]); ok {
			t.Errorf("parseConstraintTime(%q, %q) ok; want rejected", c[0], c[1])
		}
	}
}
