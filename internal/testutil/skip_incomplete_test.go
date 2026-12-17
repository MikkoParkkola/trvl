package testutil

import (
	"strings"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/models"
)

// A live probe that gets zero results must read the result's own completeness
// before calling that a failure: a partial or blocked search says "a provider did
// not answer", which is not evidence of absence. A complete search still fails.
func TestSkipIfNotComplete(t *testing.T) {
	cases := []struct {
		name     string
		c        models.Completeness
		wantSkip bool
	}{
		{"partial names its missing providers", models.Completeness{State: models.CompletenessPartial, Missing: []string{"google_flights", "skiplagged"}}, true},
		{"blocked", models.Completeness{State: models.CompletenessBlocked, Missing: []string{"google_flights"}}, true},
		{"complete does not skip", models.Completeness{State: models.CompletenessComplete}, false},
		{"empty state does not skip", models.Completeness{}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			reached := false
			ok := t.Run("probe", func(t *testing.T) {
				SkipIfNotComplete(t, tc.c)
				reached = true // not reached when the helper skips
			})
			if !ok {
				t.Fatal("the probe subtest failed")
			}
			if skipped := !reached; skipped != tc.wantSkip {
				t.Errorf("skipped = %v, want %v", skipped, tc.wantSkip)
			}
		})
	}
}

func TestSkipIfNotCompleteNamesTheProviders(t *testing.T) {
	c := models.Completeness{State: models.CompletenessPartial, Missing: []string{"google_flights", "skiplagged"}}
	msg := notCompleteSkipText(c)
	for _, want := range []string{"skip reason: ", "partial", "google_flights", "skiplagged"} {
		if !strings.Contains(msg, want) {
			t.Errorf("skip text %q lacks %q", msg, want)
		}
	}
}
