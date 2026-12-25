package ground

import (
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/MikkoParkkola/trvl/internal/models"
)

func offersFixture(t *testing.T) []byte {
	t.Helper()
	b, err := os.ReadFile("testdata/tallink_offers.html")
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// offersEnv points the offers cache at a temp home and the fetch at a stub
// that serves body (or fails when body is nil). It returns the request count.
func offersEnv(t *testing.T, body []byte) *atomic.Int32 {
	t.Helper()
	var hits atomic.Int32
	origClient, origDir, origNow := tallinkOffersClient, tallinkOffersDir, tallinkOffersNow
	tallinkOffersMem = tallinkOffersCache{}
	t.Cleanup(func() {
		tallinkOffersClient, tallinkOffersDir, tallinkOffersNow = origClient, origDir, origNow
		tallinkOffersMem = tallinkOffersCache{}
	})
	dir := t.TempDir()
	tallinkOffersDir = func() string { return dir }
	tallinkOffersClient = &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
		hits.Add(1)
		if body == nil {
			return nil, errors.New("offline")
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(string(body))), Header: http.Header{}}, nil
	})}
	return &hits
}

func codes(offers []models.GroundOffer) string {
	var c []string
	for _, o := range offers {
		c = append(c, o.Code)
	}
	return strings.Join(c, ",")
}

func TestParseTallinkOffers(t *testing.T) {
	got := parseTallinkOffers(offersFixture(t))
	byCode := map[string]tallinkOffer{}
	for _, o := range got {
		byCode[o.Code] = o
	}
	for _, bad := range []string{"NOROUTE", "EVIL1", "SCRIPT1", "bad!code"} {
		if _, ok := byCode[bad]; ok {
			t.Errorf("%s must not be parsed", bad)
		}
	}
	h := byCode["27HAPPY"]
	if h.From != "HEL" || h.To != "STO" || h.Discount != "save up to 50%" || h.ValidUntil != "2027-05-31" || h.Title != "New season, New Adventures" {
		t.Errorf("27HAPPY parsed wrong: %+v", h)
	}
	if l := byCode["LASTMINUTE"]; l.From != "TUR" || l.To != "STO" || l.Discount != "" || l.ValidUntil != "" {
		t.Errorf("LASTMINUTE parsed wrong: %+v", l)
	}
	if o := byCode["OLDSALE"]; o.Discount != "Up to 30% discount" || o.ValidUntil != "2026-01-31" {
		t.Errorf("OLDSALE parsed wrong: %+v", o)
	}
}

func TestTallinkOffersFor_MatchBothDirectionsNoMatchExpired(t *testing.T) {
	offersEnv(t, offersFixture(t))
	ctx := context.Background()

	got := tallinkOffersFor(ctx, "Helsinki", "Stockholm", "2027-03-01")
	if codes(got) != "27HAPPY" {
		t.Fatalf("Helsinki-Stockholm codes = %q", codes(got))
	}
	o := got[0]
	if o.Discount != "save up to 50%" || o.ValidUntil != "2027-05-31" || o.URL != "https://www.tallink.com/offers" || !strings.Contains(o.Note, "selected departures") {
		t.Errorf("offer fields: %+v", o)
	}
	// Other direction matches the same code.
	if c := codes(tallinkOffersFor(ctx, "Stockholm", "Helsinki", "2027-03-01")); c != "27HAPPY" {
		t.Errorf("reverse direction codes = %q", c)
	}
	// The card names Tallinn and Stockholm in its text; its link does not.
	if c := codes(tallinkOffersFor(ctx, "Tallinn", "Stockholm", "2027-03-01")); c != "27HAPPY" {
		t.Errorf("route named in the card text: codes = %q", c)
	}
	// One of the two ports named is not enough.
	if c := codes(tallinkOffersFor(ctx, "Riga", "Stockholm", "2027-03-01")); c != "" {
		t.Errorf("no-match codes = %q", c)
	}
	// Expired: travel after 31.5.2027 hides 27HAPPY; a code without a date stays.
	if c := codes(tallinkOffersFor(ctx, "Helsinki", "Stockholm", "2027-06-01")); c != "" {
		t.Errorf("expired code shown: %q", c)
	}
	if c := codes(tallinkOffersFor(ctx, "Turku", "Stockholm", "2030-01-01")); c != "LASTMINUTE" {
		t.Errorf("undated code = %q", c)
	}
	// OLDSALE ended in 2026, INTERRAIL has no date.
	if c := codes(tallinkOffersFor(ctx, "Helsinki", "Tallinn", "2027-03-01")); c != "27HAPPY,INTERRAIL" {
		t.Errorf("Helsinki-Tallinn codes = %q", c)
	}
}

func TestTallinkOffersFor_FetchedOncePerDayAndFailureCachedBriefly(t *testing.T) {
	hits := offersEnv(t, offersFixture(t))
	now := time.Date(2026, 12, 25, 10, 0, 0, 0, time.UTC)
	tallinkOffersNow = func() time.Time { return now }
	ctx := context.Background()
	tallinkOffersFor(ctx, "Helsinki", "Stockholm", "2027-03-01")
	tallinkOffersFor(ctx, "Turku", "Stockholm", "2027-03-01")
	if hits.Load() != 1 {
		t.Fatalf("fetches within a day = %d, want 1", hits.Load())
	}
	now = now.Add(25 * time.Hour)
	tallinkOffersFor(ctx, "Helsinki", "Stockholm", "2027-03-01")
	if hits.Load() != 2 {
		t.Fatalf("fetches after a day = %d, want 2", hits.Load())
	}

	// A failure shows nothing and is not retried at once, but is after a while.
	failHits := offersEnv(t, nil)
	tallinkOffersNow = func() time.Time { return now }
	if got := tallinkOffersFor(ctx, "Helsinki", "Stockholm", "2027-03-01"); len(got) != 0 {
		t.Errorf("failed fetch showed %v", got)
	}
	tallinkOffersFor(ctx, "Helsinki", "Stockholm", "2027-03-01")
	if failHits.Load() != 1 {
		t.Errorf("failure retried within the short window: %d", failHits.Load())
	}
	now = now.Add(time.Hour)
	tallinkOffersFor(ctx, "Helsinki", "Stockholm", "2027-03-01")
	if failHits.Load() != 2 {
		t.Errorf("failure not retried after the window: %d", failHits.Load())
	}
}

func TestTallinkOffersFor_BadStatusOrJunkShowsNothing(t *testing.T) {
	offersEnv(t, []byte("<html>no offers here</html>"))
	if got := tallinkOffersFor(context.Background(), "Helsinki", "Stockholm", "2027-03-01"); len(got) != 0 {
		t.Errorf("junk page showed %v", got)
	}
}

func TestAttachTallinkOffers_OnlyWithATallinkRow(t *testing.T) {
	hits := offersEnv(t, offersFixture(t))
	ctx := context.Background()

	other := &models.GroundSearchResult{Success: true, Routes: []models.GroundRoute{{Provider: "vikingline"}}}
	attachTallinkOffers(ctx, other, "Helsinki", "Stockholm", "2027-03-01")
	if hits.Load() != 0 || len(other.Offers) != 0 {
		t.Fatalf("no Tallink row: hits=%d offers=%v", hits.Load(), other.Offers)
	}

	with := &models.GroundSearchResult{Success: true, Routes: []models.GroundRoute{{Provider: "tallink"}}}
	attachTallinkOffers(ctx, with, "Helsinki", "Stockholm", "2027-03-01")
	if hits.Load() != 1 || codes(with.Offers) != "27HAPPY" {
		t.Fatalf("Tallink row: hits=%d offers=%v", hits.Load(), with.Offers)
	}

	// A Tallink fare merged under another headline provider still counts.
	merged := &models.GroundSearchResult{Success: true, Routes: []models.GroundRoute{
		{Provider: "viking line", Sources: []models.PriceSource{{Provider: "tallink silja line"}}},
	}}
	attachTallinkOffers(ctx, merged, "Helsinki", "Stockholm", "2027-03-01")
	if codes(merged.Offers) != "27HAPPY" {
		t.Errorf("merged source offers = %v", merged.Offers)
	}
}

func TestAttachTallinkOffers_FetchFailureLeavesResultUntouched(t *testing.T) {
	offersEnv(t, nil)
	res := &models.GroundSearchResult{Success: true, Routes: []models.GroundRoute{{Provider: "tallink"}}}
	attachTallinkOffers(context.Background(), res, "Helsinki", "Stockholm", "2027-03-01")
	if len(res.Offers) != 0 {
		t.Errorf("offers after failure: %v", res.Offers)
	}
}

func TestParseTallinkOffers_BookingDateAndHiddenCharacters(t *testing.T) {
	got := parseTallinkOffers([]byte(`<h3>Spring&#x9b;31m &#8238;sale</h3><p>Save up to 10%. Book until 31.1.2027.</p>` +
		`<a href="https://book.tallink.com/?from=hel&amp;to=tal&amp;voucherId=SPRING">Book</a>`))
	if len(got) != 1 || got[0].ValidUntil != "" {
		t.Fatalf("offers = %+v, want one without a travel date", got)
	}
	if strings.ContainsFunc(got[0].Title, baolauHiddenRune) {
		t.Errorf("title %q keeps hidden characters", got[0].Title)
	}
}

func TestLoadTallinkOffers_ShortOrCancelledSearchLeavesNoTrace(t *testing.T) {
	hits := offersEnv(t, offersFixture(t))
	short, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if got := loadTallinkOffers(short); got != nil || hits.Load() != 0 {
		t.Errorf("a search short of time read the page: hits=%d", hits.Load())
	}
	gone, cancelNow := context.WithCancel(context.Background())
	cancelNow()
	tallinkOffersClient = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		return nil, r.Context().Err() // as a real transport answers a cancelled request
	})}
	loadTallinkOffers(gone)
	if !tallinkOffersMem.FetchedAt.IsZero() {
		t.Error("a cancelled search was recorded as a read")
	}
}

func TestLoadTallinkOffers_OneReadWithoutAWritableHome(t *testing.T) {
	hits := offersEnv(t, offersFixture(t))
	tallinkOffersDir = func() string { return "" }
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() { loadTallinkOffers(context.Background()) })
	}
	wg.Wait()
	if hits.Load() != 1 {
		t.Errorf("page reads = %d, want 1", hits.Load())
	}
}

func TestRoundTripKeepsEachCodeOnce(t *testing.T) {
	happy := models.GroundOffer{Provider: "tallink", Code: "27HAPPY"}
	late := models.GroundOffer{Provider: "tallink", Code: "LASTMINUTE"}
	seedGroundCache("OfferFrom", "OfferTo", "2099-12-20", "tallink", 30, happy)
	seedGroundCache("OfferTo", "OfferFrom", "2099-12-27", "tallink", 35, happy, late)
	res, err := SearchByName(context.Background(), "OfferFrom", "OfferTo", "2099-12-20", SearchOptions{Currency: "EUR", ReturnDate: "2099-12-27"})
	if err != nil {
		t.Fatal(err)
	}
	if codes(res.Offers) != "27HAPPY,LASTMINUTE" {
		t.Errorf("round-trip codes = %q, want each once", codes(res.Offers))
	}
}
