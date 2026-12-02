package hotels

import (
	"context"
	"regexp"
	"slices"
	"testing"
	"time"

	"github.com/MikkoParkkola/trvl/internal/testutil"
)

// bluegroundSitemapMarkets is the market list read from Blueground's sitemap
// index on 2026-12-02, the snapshot bluegroundMarkets was built from.
var bluegroundSitemapMarkets = []string{
	"ath", "atx", "ber", "bos", "bsl", "cai", "chi", "den", "lax", "mia", "nyc",
	"par", "prg", "ruh", "san", "sea", "sfo", "tlv", "tyo", "vie", "wdc", "zrh",
}

// TestLiveBluegroundMarketsMatchSitemap fails when Blueground opens or closes a
// market, so the table that decides "not served" gets refreshed. Opt in with
// TRVL_TEST_LIVE_PROBES=1.
func TestLiveBluegroundMarketsMatchSitemap(t *testing.T) {
	testutil.RequireLiveProbe(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	body, err := bluegroundGet(ctx, bluegroundBaseURL+"/sitemap.xml")
	if err != nil {
		t.Fatalf("fetch sitemap index: %v", err)
	}
	var live []string
	for _, m := range regexp.MustCompile(`/sitemap\.([a-z]{3})\.xml`).FindAllSubmatch(body, -1) {
		live = append(live, string(m[1]))
	}
	slices.Sort(live)
	live = slices.Compact(live)
	if !slices.Equal(live, bluegroundSitemapMarkets) {
		t.Errorf("Blueground markets changed: sitemap lists %v, table was built from %v; refresh bluegroundMarkets", live, bluegroundSitemapMarkets)
	}
	if len(bluegroundMarkets) != len(bluegroundSitemapMarkets) {
		t.Errorf("bluegroundMarkets has %d entries, the sitemap snapshot %d", len(bluegroundMarkets), len(bluegroundSitemapMarkets))
	}
}
