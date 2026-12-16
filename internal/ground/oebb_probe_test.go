package ground

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/MikkoParkkola/trvl/internal/providers"
	"github.com/MikkoParkkola/trvl/internal/testutil"
)

var probeTitle = regexp.MustCompile(`<title>([^<]*)</title>`)

// oebbBlockSignature reports whether text carries the title of the shop's own
// block pages: the Cloudflare challenge or its "access restricted" page.
func oebbBlockSignature(text string) bool {
	lower := strings.ToLower(text)
	return strings.Contains(lower, "access temporarily restricted") || strings.Contains(lower, "just a moment")
}

// oebbIsShopBlock reports whether an answer is the shop's own block page: the
// numeric status is 403 AND the title is a known block-page title.
func oebbIsShopBlock(status int, title string) bool {
	return status == http.StatusForbidden && oebbBlockSignature(title)
}

// oebbErrStatusRE reads the status from the front of an error built by
// httpStatusError ("oebb shop token: HTTP 403: ...").
var oebbErrStatusRE = regexp.MustCompile(`^oebb shop \w+: HTTP (\d{3})\b`)

// oebbErrStatus is the numeric HTTP status of a shop error, read from the front
// of the text so digits in a page title cannot stand in for it; 0 when there is
// none.
func oebbErrStatus(err error) int {
	m := oebbErrStatusRE.FindStringSubmatch(err.Error())
	if m == nil {
		return 0
	}
	status, _ := strconv.Atoi(m[1])
	return status
}

func TestOebbIsShopBlockNeedsStatus403AndKnownTitle(t *testing.T) {
	for _, c := range []struct {
		status int
		title  string
		want   bool
	}{
		{403, "Just a moment...", true},
		{403, "Zugriff vorübergehend eingeschränkt | Access temporarily restricted", true},
		{429, "Just a moment...", false},
		{503, "Access temporarily restricted", false},
		{403, "Gateway timeout", false},
	} {
		if got := oebbIsShopBlock(c.status, c.title); got != c.want {
			t.Errorf("oebbIsShopBlock(%d, %q) = %v, want %v", c.status, c.title, got, c.want)
		}
	}
}

func TestOebbErrStatusReadsTheNumericStatusNotTheTitle(t *testing.T) {
	for _, c := range []struct {
		err  error
		want int
	}{
		{errors.New("oebb shop token: HTTP 403: rate limited (Just a moment...)"), 403},
		{errors.New("oebb shop token: HTTP 429: rate limited (Just a moment... 403)"), 429},
		{errors.New("oebb shop browser client: tls-client boom"), 0},
		{errors.New("oebb shop token decode: invalid character"), 0},
	} {
		if got := oebbErrStatus(c.err); got != c.want {
			t.Errorf("oebbErrStatus(%q) = %d, want %d", c.err, got, c.want)
		}
	}
}

// TestLiveProbe_OebbShopClientSignature asks the shop token endpoint once per
// client signature in one run, so every arm sees the same IP and minute. The
// required arm is production's own token helper (the Chrome-fingerprint
// client); the other three are controls that show why it is needed.
func TestLiveProbe_OebbShopClientSignature(t *testing.T) {
	testutil.RequireLiveProbe(t)
	tier1, err := providers.NewTier1Client()
	if err != nil {
		t.Fatalf("tier1 client: %v", err)
	}
	goClient := &http.Client{Timeout: 30 * time.Second}
	controls := []struct {
		name string
		do   func(*http.Request) (*http.Response, error)
		ua   string
	}{
		{"go-default-ua", goClient.Do, ""},
		{"go-browser-ua", goClient.Do, oebbBrowserUA},
		{"tls-client-no-ua", tier1.Do, ""},
	}
	gotToken := map[string]bool{}
	blockPage := map[string]bool{} // arm -> answered with the shop's 403 block page
	for _, arm := range controls {
		req, err := http.NewRequest(http.MethodGet, oebbShopBase+"/api/domain/v1/anonymousToken", nil)
		if err != nil {
			t.Fatal(err)
		}
		oebbShopSetHeaders(req, "")
		// The arm alone decides the User-Agent: a control arm must send its
		// client's own default, not whatever the production helper sets.
		req.Header.Del("User-Agent")
		if arm.ua != "" {
			req.Header.Set("User-Agent", arm.ua)
		}
		resp, err := arm.do(req)
		if err != nil {
			// A transport error is an arm result, not a reason to skip: it is not a
			// confirmed block page, so it can never make the run a skip.
			t.Logf("arm=%s at=%s error=%v", arm.name, time.Now().UTC().Format(time.TimeOnly), err)
			continue
		}
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 64*1024))
		_ = resp.Body.Close()
		title := ""
		if m := probeTitle.FindSubmatch(body); m != nil {
			title = string(m[1])
		}
		var tok oebbShopAnonymousTokenResponse
		hasToken := resp.StatusCode == http.StatusOK && json.Unmarshal(body, &tok) == nil && tok.AccessToken != ""
		t.Logf("arm=%s at=%s status=%d token=%v title=%q", arm.name, time.Now().UTC().Format(time.TimeOnly), resp.StatusCode, hasToken, title)
		gotToken[arm.name] = hasToken
		blockPage[arm.name] = oebbIsShopBlock(resp.StatusCode, title)
		time.Sleep(2 * time.Second)
	}

	// Required arm: the production token helper with the production client
	// factory (the package init disables it for the fixture tests).
	origTier1 := oebbShopTier1
	t.Cleanup(func() { oebbShopTier1, oebbShopFetcher = origTier1, nil })
	oebbShopTier1, oebbShopFetcher = newOebbShopTier1, nil
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	_, prodErr := oebbShopGetToken(ctx)
	t.Logf("arm=production-tls-client at=%s err=%v", time.Now().UTC().Format(time.TimeOnly), prodErr)
	if prodErr != nil {
		// Skip only when all four arms show the shop's own block page (numeric
		// status 403 and a known title, checked the same way on every arm); a
		// timeout, another status or an unknown page on any arm, the production
		// one included, is a failure with the arm results logged.
		blockedEverywhere := oebbIsShopBlock(oebbErrStatus(prodErr), prodErr.Error())
		for _, c := range controls {
			blockedEverywhere = blockedEverywhere && blockPage[c.name]
		}
		if blockedEverywhere {
			t.Skipf("skip reason: SKIPPED, NOT PASSED: the shop answered every arm, the production client included, with its 403 block page (%v). Either this runner's network is blocked or the Chrome fingerprint is now refused; this probe cannot tell which. Check the shop by hand.", prodErr)
		}
		t.Errorf("production shop client obtained no token and not every arm showed the block page (%v): %v", blockPage, prodErr)
	}
	// The Go-default control must stay refused, or the run proves nothing
	// about why a browser client is needed.
	if gotToken["go-default-ua"] {
		t.Error("go-default-ua control obtained a token: the shop no longer keys on User-Agent")
	}
	if gotToken["go-browser-ua"] {
		t.Log("NOTE: plain Go TLS with the browser User-Agent also gets a token on this network; the Chrome-fingerprint client is not required here (the CI runner's network may differ). If this appears on the CI runner, the shop has changed upstream.")
	}
}

// oebbProbeMgate posts a HAFAS mgate envelope and returns the raw body.
func oebbProbeMgate(t *testing.T, envelope map[string]any) []byte {
	t.Helper()
	payload, err := json.Marshal(envelope)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, oebbMgateEndpoint, bytes.NewReader(payload))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := oebbClient.Do(req)
	if err != nil {
		testutil.SkipIfTransient(t, err)
		t.Fatalf("mgate: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 5*1024*1024))
	if err != nil {
		t.Fatalf("mgate read: %v", err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("mgate: HTTP %d", resp.StatusCode)
	}
	return body
}

// TestLiveProbe_OebbHafasTripSearch runs the timetable fallback's request
// (Prague -> Wien Hbf) against live HAFAS and parses it with the production
// parser. HAFAS answers errors with HTTP 200, so svcResL[0].err is checked.
func TestLiveProbe_OebbHafasTripSearch(t *testing.T) {
	testutil.RequireLiveProbe(t)
	from, _ := LookupOebbStation("prague")
	to, _ := LookupOebbStation("vienna")
	day := time.Now().AddDate(0, 0, 2)
	body := oebbProbeMgate(t, oebbTripSearchRequest(from.ExtID, to.ExtID, day.Format("20060102"), "060000"))
	printCapture(t, "oebb_hafas_tripsearch_praha_wien_"+time.Now().UTC().Format("2006-01-02")+".json", body)

	var env struct {
		SvcResL []struct {
			Err    string      `json:"err"`
			ErrTxt string      `json:"errTxt"`
			Res    oebbTripRes `json:"res"`
		} `json:"svcResL"`
	}
	if err := json.Unmarshal(body, &env); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(env.SvcResL) == 0 || env.SvcResL[0].Err != "OK" {
		t.Fatalf("mgate service error: %+v", env.SvcResL)
	}
	routes := parseOebbConnections(env.SvcResL[0].Res, from, to, day.Format("2006-01-02"), "EUR")
	if len(routes) == 0 {
		t.Fatal("no connections Prague -> Wien Hbf")
	}
	for _, r := range routes {
		t.Logf("%s -> %s transfers=%d legs=%d", r.Departure.Time, r.Arrival.Time, r.Transfers, len(r.Legs))
	}
}

// TestLiveProbe_OebbStationIDs looks each audited station up in ÖBB HAFAS
// by the table's own name: the best match must carry the table's ExtID and
// that name. (HAFAS LocMatch never lists Vienna's 8103000 by name;
// TestOebbTripFixtureRailEndsAtViennaExtID covers Vienna.)
func TestLiveProbe_OebbStationIDs(t *testing.T) {
	testutil.RequireLiveProbe(t)
	for _, city := range []string{"warsaw", "krakow", "kraków"} {
		station, ok := LookupOebbStation(city)
		if !ok {
			t.Fatalf("no oebb station for %q", city)
		}
		got := oebbFirstLocMatch(t, oebbProbeMgate(t, oebbLocMatchRequest(station.Name)))
		t.Logf("%s: HAFAS %q extId=%s, table %q ExtID=%s", city, got.Name, got.ExtID, station.Name, station.ExtID)
		if got.ExtID != station.ExtID || upstreamStationName(got.Name) != station.Name {
			t.Errorf("%s: table has %q (%s), HAFAS best match is %q (%s)", city, station.Name, station.ExtID, got.Name, got.ExtID)
		}
	}
}
