package hotels

import (
	"context"
	"regexp"
	"slices"
	"testing"
	"time"

	"github.com/MikkoParkkola/trvl/internal/testutil"
)

// bluegroundTableCodes lists the sitemap code of every market in the table.
func bluegroundTableCodes() []string {
	codes := make([]string, 0, len(bluegroundMarkets))
	for _, m := range bluegroundMarkets {
		codes = append(codes, m.code)
	}
	slices.Sort(codes)
	return codes
}

// Each market carries a distinct three-letter sitemap code, so the live check
// below can compare the table with Blueground code by code.
func TestBluegroundMarketCodesDistinct(t *testing.T) {
	codes := bluegroundTableCodes()
	shape := regexp.MustCompile(`^[a-z]{3}$`)
	for i, c := range codes {
		if !shape.MatchString(c) {
			t.Errorf("market code %q is not three lowercase letters", c)
		}
		if i > 0 && codes[i-1] == c {
			t.Errorf("market code %q appears twice", c)
		}
	}
}

// TestProbeBluegroundMarketsMatchSitemap fails when Blueground opens or closes a
// market, so the table that decides "not served" gets refreshed. Opt in with
// TRVL_TEST_LIVE_PROBES=1.
func TestProbeBluegroundMarketsMatchSitemap(t *testing.T) {
	testutil.RequireLiveProbe(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	body, err := bluegroundGet(ctx, bluegroundBaseURL+"/sitemap.xml")
	if err != nil {
		testutil.SkipIfTransient(t, err)
		t.Fatalf("fetch sitemap index: %v", err)
	}
	var live []string
	for _, m := range regexp.MustCompile(`/sitemap\.([a-z]{3})\.xml`).FindAllSubmatch(body, -1) {
		live = append(live, string(m[1]))
	}
	slices.Sort(live)
	live = slices.Compact(live)
	if table := bluegroundTableCodes(); !slices.Equal(live, table) {
		t.Errorf("Blueground markets changed: sitemap lists %v, table has %v; refresh bluegroundMarkets", live, table)
	}
}
