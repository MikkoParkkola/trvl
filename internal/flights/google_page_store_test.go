package flights

// MIK-11488: Google's results page is kept for three hours as the fares parsed
// from it, so a repeated or re-filtered search shows them without asking
// Google again. These tests run offline against a local stub.

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/MikkoParkkola/trvl/internal/batchexec"
	"github.com/MikkoParkkola/trvl/internal/models"
)

const storeCookieMarker = "STORE-SECRET-COOKIE-7731"

// storeStub answers the results page with body, counts page requests, and
// sets a cookie header the store must never keep. delay holds each answer
// back, so concurrent searches overlap.
type storeStub struct {
	pages atomic.Int32
	body  string
	delay time.Duration
	url   string
}

func newStoreStub(t *testing.T, body string, delay time.Duration) *storeStub {
	t.Helper()
	s := &storeStub{body: body, delay: delay}
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/travel/flights" {
			_, _ = w.Write([]byte("ok"))
			return
		}
		s.pages.Add(1)
		time.Sleep(s.delay)
		w.Header().Set("Set-Cookie", "NID="+storeCookieMarker)
		_, _ = w.Write([]byte(s.body))
	}))
	t.Cleanup(ts.Close)
	s.url = ts.URL
	return s
}

// storeEnv points the store at a folder under a temp home and the clock at a
// fixed time the test can move. It returns the folder and the clock.
func storeEnv(t *testing.T) (string, *time.Time) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	dir := filepath.Join(home, ".trvl", "cache", "google-pages")
	now := time.Date(2026, 6, 1, 11, 5, 0, 0, time.UTC)
	beforeDir, beforeNow := pageStoreDir, pageStoreNow
	pageStoreDir = func() string { return dir }
	pageStoreNow = func() time.Time { return now }
	t.Cleanup(func() { pageStoreDir, pageStoreNow = beforeDir, beforeNow })
	return dir, &now
}

func storedFiles(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return names
}

var berBcn = SearchOptions{Adults: 1, Currency: "EUR"}

// The same page request twice is one page: the second search is answered with
// the stored fares and says when Google gave them.
func TestStoredPageAnswersTheSameSearchTwice(t *testing.T) {
	_, now := storeEnv(t)
	page, _ := livePage(t)
	stub := newStoreStub(t, page, 0)
	client := batchexec.NewTestClient(stub.url)
	fetched := *now

	first, err := searchGoogleFlightsWithClient(context.Background(), client, "BER", "BCN", "2026-08-18", berBcn)
	if err != nil || len(first.Flights) == 0 {
		t.Fatalf("first search gave %+v, err %v", first, err)
	}
	*now = now.Add(2 * time.Hour)
	second, err := searchGoogleFlightsWithClient(context.Background(), client, "BER", "BCN", "2026-08-18", berBcn)
	if err != nil {
		t.Fatalf("second search: %v", err)
	}
	if got := stub.pages.Load(); got != 1 {
		t.Fatalf("%d pages sent for one search asked twice, want 1", got)
	}
	if len(second.Flights) != len(first.Flights) || second.Flights[0].Price != first.Flights[0].Price {
		t.Fatalf("stored fares differ from the page's: %d rows at %v, want %d rows at %v",
			len(second.Flights), second.Flights[0].Price, len(first.Flights), first.Flights[0].Price)
	}
	if !second.PageRetrievedAt.Equal(fetched) {
		t.Fatalf("stored fares are dated %v, want the page's own time %v", second.PageRetrievedAt, fetched)
	}
}

// The store keeps the page's fares whole and as Google listed them: a search
// with a price limit must not hide the rest from the next one without it.
func TestStoredFaresAreWholeAndUnfiltered(t *testing.T) {
	storeEnv(t)
	page, _ := livePage(t)
	stub := newStoreStub(t, page, 0)
	client := batchexec.NewTestClient(stub.url)
	ctx := WithGoogleGrant(context.Background())
	limited := berBcn
	limited.MaxPrice, limited.MaxDuration = 1, 1 // trvl applies both; an airline makes another page

	asked, err := SearchGooglePage(ctx, client, "BER", "BCN", "2026-08-18", limited)
	if err != nil {
		t.Fatal(err)
	}
	stored, err := SearchGooglePage(WithGoogleGrant(context.Background()), client, "BER", "BCN", "2026-08-18", berBcn)
	if err != nil {
		t.Fatal(err)
	}
	if got := stub.pages.Load(); got != 1 || stored.PageRetrievedAt.IsZero() {
		t.Fatalf("%d pages, stored at %v: want the second search answered from the store", got, stored.PageRetrievedAt)
	}
	live, _ := json.Marshal(asked.Flights)
	kept, _ := json.Marshal(stored.Flights)
	if len(asked.Flights) == 0 || string(live) != string(kept) || !reflect.DeepEqual(asked.Flights, stored.Flights) {
		t.Errorf("stored fares differ from the page's %d rows:\n%s\n%s", len(asked.Flights), live, kept)
	}
}

// A one-pair page and a list page of the same address hold different fields,
// so neither may answer for the other.
func TestPairAndListPagesNeverShareAnEntry(t *testing.T) {
	u := GooglePageURL("BER", "BCN", "2026-08-18", berBcn)
	if pageStoreKey("pair", u) == pageStoreKey("list", u) {
		t.Error("a one-pair page and a list page share one stored entry")
	}
}

// An entry dated ahead of the clock (the clock was set back) has no known age.
func TestStoredPageFromTheFutureIsNotUsed(t *testing.T) {
	_, now := storeEnv(t)
	key := pageStoreKey("pair", "https://www.google.com/travel/flights?tfs=x")
	writeStoredPage(key, storedPage{RetrievedAt: now.Add(time.Hour), Flights: []models.FlightResult{{Price: 1}}})
	if _, ok := readStoredPage(key); ok {
		t.Error("an entry dated an hour ahead of the clock was used")
	}
}

// The sweep deletes only files this store names.
func TestStoredSweepLeavesOtherFilesAlone(t *testing.T) {
	dir, now := storeEnv(t)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	other := filepath.Join(dir, "notes.json")
	if err := os.WriteFile(other, []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	old := now.Add(-24 * time.Hour)
	if err := os.Chtimes(other, old, old); err != nil {
		t.Fatal(err)
	}
	sweepPageStore(dir, *now)
	if _, err := os.Stat(other); err != nil {
		t.Errorf("the sweep deleted a file that is not its own: %v", err)
	}
}

// Another cabin or another currency is another page request: it asks again.
func TestAnotherCabinOrCurrencyAsksAgain(t *testing.T) {
	storeEnv(t)
	page, _ := livePage(t)
	stub := newStoreStub(t, page, 0)
	client := batchexec.NewTestClient(stub.url)
	ask := func(o SearchOptions) {
		t.Helper()
		if _, err := searchGoogleFlightsWithClient(context.Background(), client, "BER", "BCN", "2026-08-18", o); err != nil {
			t.Fatal(err)
		}
	}
	ask(berBcn)
	business := berBcn
	business.CabinClass = 3
	ask(business)
	pounds := berBcn
	pounds.Currency = "GBP"
	ask(pounds)
	if got := stub.pages.Load(); got != 3 {
		t.Fatalf("%d pages for three different page requests, want 3", got)
	}
	ask(berBcn)
	ask(business)
	if got := stub.pages.Load(); got != 3 {
		t.Fatalf("%d pages after repeating two of them, want still 3", got)
	}
}

// Fares older than three hours are not used, and the file is deleted when the
// folder is next touched.
func TestStoredPageIsNotUsedPastThreeHours(t *testing.T) {
	dir, now := storeEnv(t)
	page, _ := livePage(t)
	stub := newStoreStub(t, page, 0)
	client := batchexec.NewTestClient(stub.url)
	ask := func() {
		t.Helper()
		if _, err := searchGoogleFlightsWithClient(context.Background(), client, "BER", "BCN", "2026-08-18", berBcn); err != nil {
			t.Fatal(err)
		}
	}
	ask()
	*now = now.Add(3*time.Hour - time.Second)
	ask()
	if got := stub.pages.Load(); got != 1 {
		t.Fatalf("%d pages just under 3 h later, want the stored one used", got)
	}
	*now = now.Add(2 * time.Second)
	// Another search touches the folder: the expired file goes.
	other := berBcn
	other.CabinClass = 2
	if _, err := searchGoogleFlightsWithClient(context.Background(), client, "BER", "BCN", "2026-08-18", other); err != nil {
		t.Fatal(err)
	}
	if got := stub.pages.Load(); got != 2 {
		t.Fatalf("%d pages, want 2 (the other cabin)", got)
	}
	if got := len(storedFiles(t, dir)); got != 1 {
		t.Fatalf("%d files after the sweep, want only the new one: %v", got, storedFiles(t, dir))
	}
	ask()
	if got := stub.pages.Load(); got != 3 {
		t.Fatalf("%d pages, want the expired page asked again (3)", got)
	}
}

// A refused page, a layout failure and an empty answer are never stored.
func TestRefusedOrBrokenPageIsNotStored(t *testing.T) {
	for name, body := range map[string]string{
		"refused":       pageRefusalBody,
		"no data block": `<html><script>AF_initDataCallback({key: 'ds:0', hash: '1', data:[], sideChannel: {}});</script></html>`,
	} {
		t.Run(name, func(t *testing.T) {
			dir, _ := storeEnv(t)
			stub := newStoreStub(t, body, 0)
			client := batchexec.NewTestClient(stub.url)
			if _, err := searchGoogleFlightsWithClient(context.Background(), client, "BER", "BCN", "2026-08-18", berBcn); err == nil {
				t.Fatal("search succeeded on a page that is not results")
			}
			if files := storedFiles(t, dir); len(files) != 0 {
				t.Fatalf("stored %v for a page that was not served", files)
			}
		})
	}
}

// The file holds fares and a time, nothing of the page, the headers or the
// consent cookie; it is owner-only.
func TestStoredFileHoldsNoHeaderOrCookie(t *testing.T) {
	dir, _ := storeEnv(t)
	page, _ := livePage(t)
	stub := newStoreStub(t, page, 0)
	client := batchexec.NewTestClient(stub.url)
	if _, err := searchGoogleFlightsWithClient(context.Background(), client, "BER", "BCN", "2026-08-18", berBcn); err != nil {
		t.Fatal(err)
	}
	files := storedFiles(t, dir)
	if len(files) != 1 {
		t.Fatalf("%d files stored, want 1: %v", len(files), files)
	}
	raw, err := os.ReadFile(filepath.Join(dir, files[0]))
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	for _, banned := range []string{storeCookieMarker, "Set-Cookie", "Cookie", batchexec.GoogleConsentCookie, "AF_initDataCallback", "<html", "User-Agent"} {
		if strings.Contains(text, banned) {
			t.Fatalf("stored file contains %q", banned)
		}
	}
	if !strings.Contains(text, "retrieved_at") {
		t.Fatalf("stored file does not say when the fares were retrieved: %s", text)
	}
	if runtime.GOOS == "windows" {
		return
	}
	if info, err := os.Stat(filepath.Join(dir, files[0])); err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("file mode %v (err %v), want 0600", info.Mode().Perm(), err)
	}
	if info, err := os.Stat(dir); err != nil || info.Mode().Perm() != 0o700 {
		t.Fatalf("folder mode %v (err %v), want 0700", info.Mode().Perm(), err)
	}
}

// Two searches for the same page started together, from two processes (two
// clients sharing the lock folder), spend one page: the second re-checks the
// store once it has won admission.
func TestSimultaneousIdenticalSearchesSpendOnePage(t *testing.T) {
	storeEnv(t)
	page, _ := livePage(t)
	stub := newStoreStub(t, page, 300*time.Millisecond)
	lockDir := t.TempDir()
	a := batchexec.NewTestClientIn(stub.url, lockDir)
	b := batchexec.NewTestClientIn(stub.url, lockDir)

	var wg sync.WaitGroup
	errs := make([]error, 2)
	rows := make([]int, 2)
	for i, c := range []*batchexec.Client{a, b} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			res, err := searchGoogleFlightsWithClient(context.Background(), c, "BER", "BCN", "2026-08-18", berBcn)
			errs[i] = err
			if res != nil {
				rows[i] = len(res.Flights)
			}
		}()
	}
	wg.Wait()
	for i := range errs {
		if errs[i] != nil || rows[i] == 0 {
			t.Fatalf("search %d gave %d rows, err %v", i, rows[i], errs[i])
		}
	}
	if got := stub.pages.Load(); got != 1 {
		t.Fatalf("%d pages for two simultaneous identical searches, want 1", got)
	}
}

// The global --no-cache skips the stored page; the fares it fetches are still
// kept for the next search without it.
func TestNoCacheSkipsTheStoredPage(t *testing.T) {
	storeEnv(t)
	page, _ := livePage(t)
	stub := newStoreStub(t, page, 0)
	client := batchexec.NewTestClient(stub.url)
	ask := func(c *batchexec.Client) {
		t.Helper()
		if _, err := searchGoogleFlightsWithClient(context.Background(), c, "BER", "BCN", "2026-08-18", berBcn); err != nil {
			t.Fatal(err)
		}
	}
	ask(client)
	client.SetNoCache(true)
	ask(client)
	if got := stub.pages.Load(); got != 2 {
		t.Fatalf("%d pages with --no-cache after a stored one, want 2", got)
	}
	client.SetNoCache(false)
	ask(client)
	if got := stub.pages.Load(); got != 2 {
		t.Fatalf("%d pages, want the page fetched under --no-cache kept (2)", got)
	}
}

// While Google's pause runs nothing is sent, and a stored answer is still
// served: the fares are dated, so the row stays true.
func TestStoredPageIsServedWhileGoogleIsPaused(t *testing.T) {
	storeEnv(t)
	page, _ := livePage(t)
	var refuse atomic.Bool
	var pages atomic.Int32
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		pages.Add(1)
		if refuse.Load() {
			_, _ = w.Write([]byte(pageRefusalBody))
			return
		}
		_, _ = w.Write([]byte(page))
	}))
	t.Cleanup(ts.Close)
	client := batchexec.NewTestClient(ts.URL)
	ask := func(o SearchOptions) error {
		_, err := searchGoogleFlightsWithClient(context.Background(), client, "BER", "BCN", "2026-08-18", o)
		return err
	}
	if err := ask(berBcn); err != nil {
		t.Fatal(err)
	}
	refuse.Store(true)
	business := berBcn
	business.CabinClass = 3
	if err := ask(business); err == nil {
		t.Fatal("refused page did not fail the search")
	}
	sent := pages.Load()
	if err := ask(berBcn); err != nil {
		t.Fatalf("stored answer not served during the pause: %v", err)
	}
	if pages.Load() != sent {
		t.Fatal("a page was sent during the pause")
	}
}

// A search that holds no grant to ask Google (a date sweep day, a savings
// pass) is not served stored fares: that would put Google fares on some days
// of a ranking and not others.
func TestNoGrantCallerIsNotServedStoredFares(t *testing.T) {
	storeEnv(t)
	page, _ := livePage(t)
	stub := newStoreStub(t, page, 0)
	client := batchexec.NewTestClient(stub.url)
	if _, err := searchGoogleFlightsWithClient(context.Background(), client, "BER", "BCN", "2026-08-18", berBcn); err != nil {
		t.Fatal(err)
	}
	if _, err := SearchGooglePage(context.Background(), client, "BER", "BCN", "2026-08-18", berBcn); !pageAllowanceSpent(err) {
		t.Fatalf("a caller with no grant gave %v, want not asked", err)
	}
}

// At most 200 entries are kept; the oldest go first.
func TestStoreKeepsAtMost200Entries(t *testing.T) {
	dir, now := storeEnv(t)
	for i := range 205 {
		*now = now.Add(time.Second)
		writeStoredPage(pageStoreKey("pair", "https://example.test/?tfs="+string(rune('a'+i%26))+strings.Repeat("x", i)+"&curr=EUR"),
			storedPage{RetrievedAt: *now})
	}
	if got := len(storedFiles(t, dir)); got != 200 {
		t.Fatalf("%d entries kept, want 200", got)
	}
}

// The Google row of a search answered from the store says how old the fares
// are, in the JSON field and in the line a person reads.
func TestStoredAnswerRowSaysHowOldTheFaresAre(t *testing.T) {
	_, now := storeEnv(t)
	client, pages := pageCounter(t, oneWayPage(t))
	ask := func() *models.FlightSearchResult {
		t.Helper()
		res, err := SearchFlightsWithClient(WithGoogleGrant(context.Background()), client, "HEL", "NRT", "2026-06-15", SearchOptions{})
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	ask()
	*now = now.Add(2 * time.Hour)
	res := ask()
	if got := pages.Load(); got != 1 {
		t.Fatalf("%d pages for the same search twice, want 1", got)
	}
	var google *models.ProviderStatus
	for i := range res.ProviderStatuses {
		if res.ProviderStatuses[i].ID == "google_flights" {
			google = &res.ProviderStatuses[i]
		}
	}
	if google == nil || google.Status != models.StatusOK || google.RetrievedAt != "2026-06-01T11:05:00Z" {
		t.Fatalf("Google row = %+v, want ok with retrieved_at 2026-06-01T11:05:00Z", google)
	}
	if got := models.FareAgeLines(res.ProviderStatuses, *now, time.UTC); got != "Google fares from 11:05, 2 h ago" {
		t.Fatalf("age line = %q", got)
	}
}

// The return trip's Google row says it too.
func TestStoredReturnAnswerSaysHowOldTheFaresAre(t *testing.T) {
	_, now := storeEnv(t)
	client, pages := pageCounter(t, []byte(liveRoundTripPage(t)))
	for _, want := range []string{"", "2026-06-01T11:05:00Z"} {
		_, rows := searchGoogleNativeRoundTrip(WithGoogleGrant(t.Context()), client, "BER", "BCN", "2026-08-18", "2026-08-25", SearchOptions{}, "")
		if len(rows) != 1 || rows[0].RetrievedAt != want {
			t.Fatalf("rows %+v, want one dated %q", rows, want)
		}
		*now = now.Add(2 * time.Hour)
	}
	if got := pages.Load(); got != 1 {
		t.Errorf("%d pages, want 1", got)
	}
}
