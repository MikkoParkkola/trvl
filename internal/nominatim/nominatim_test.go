package nominatim

import (
	"bytes"
	"context"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/time/rate"
)

func TestAnUnusableSettingWarnsOnceOnStderrAndAGoodOrEmptyOneStaysQuiet(t *testing.T) {
	var buf bytes.Buffer
	oldOut, oldOnce := warnOut, warnOnce
	warnOut, warnOnce = &buf, new(sync.Once)
	t.Cleanup(func() { warnOut, warnOnce = oldOut, oldOnce })

	t.Setenv(EnvURL, "")
	_ = searchURL()
	t.Setenv(EnvURL, "http://localhost:8088/search")
	_ = searchURL()
	if buf.Len() != 0 {
		t.Fatalf("a good or empty setting must not warn: %q", buf.String())
	}
	t.Setenv(EnvURL, "ftp://nope.test/search")
	for i := 0; i < 3; i++ {
		if got := searchURL(); got != DefaultSearchURL {
			t.Fatalf("SearchURL = %q", got)
		}
	}
	out := buf.String()
	if strings.Count(out, "\n") != 1 || !strings.Contains(out, EnvURL) || !strings.Contains(out, "public") {
		t.Fatalf("want one line naming %s and the public server, got %q", EnvURL, out)
	}
}

func TestSearchURLUsesTheEnvSettingOnlyWhenItIsAUsableURL(t *testing.T) {
	cases := []struct{ env, want string }{
		{"", DefaultSearchURL},
		{"   ", DefaultSearchURL},
		{"not a url", DefaultSearchURL},
		{"ftp://example.test/search", DefaultSearchURL},
		{"https://", DefaultSearchURL},
		{"https://:443/search", DefaultSearchURL},
		{"http://localhost:8088/search", "http://localhost:8088/search"},
		{"https://geo.example.test/search", "https://geo.example.test/search"},
	}
	for _, c := range cases {
		t.Setenv(EnvURL, c.env)
		if got := searchURL(); got != c.want {
			t.Errorf("%s=%q: SearchURL = %q, want %q", EnvURL, c.env, got, c.want)
		}
	}
}

func TestRequestURLMergesParamsIntoAnExistingQuery(t *testing.T) {
	t.Setenv(EnvURL, "https://geo.example.test/search?email=me%40example.test#frag")
	got := requestURL(searchURL(), url.Values{"q": {"Oslo"}, "format": {"json"}})
	u, err := url.Parse(got)
	if err != nil || u.Fragment != "" || u.Query().Get("email") != "me@example.test" ||
		u.Query().Get("q") != "Oslo" || u.Query().Get("format") != "json" || strings.Count(got, "?") != 1 {
		t.Fatalf("RequestURL = %q (%v)", got, err)
	}
}

func TestEveryPublicSpellingIsLimitedAndOtherHostsAreNot(t *testing.T) {
	for _, e := range []string{
		DefaultSearchURL,
		"HTTPS://NOMINATIM.OpenStreetMap.org/search?q=a",
		"https://nominatim.openstreetmap.org./search",
		"https://nominatim.openstreetmap.org:443/search",
	} {
		if !isPublic(e) {
			t.Errorf("%q must count as the public server", e)
		}
	}
	for _, e := range []string{"http://localhost:8088/search", "https://geo.example.test/search", "::bad"} {
		if isPublic(e) {
			t.Errorf("%q must not count as the public server", e)
		}
	}
}

func TestWaitSpacesPublicServerRequestsAndLeavesOtherServersAlone(t *testing.T) {
	old := limiter
	limiter = rate.NewLimiter(rate.Every(150*time.Millisecond), 1)
	t.Cleanup(func() { limiter = old })

	ctx := context.Background()
	if err := wait(ctx, DefaultSearchURL+"?q=a"); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	if err := wait(ctx, DefaultSearchURL+"?q=b"); err != nil {
		t.Fatal(err)
	}
	if d := time.Since(start); d < 100*time.Millisecond {
		t.Errorf("second public request waited only %v", d)
	}
}

func TestCustomServersNeverTouchTheLimiter(t *testing.T) {
	old := limiter
	limiter = rate.NewLimiter(rate.Every(time.Hour), 1)
	t.Cleanup(func() { limiter = old })
	_ = wait(context.Background(), DefaultSearchURL) // the only token is now spent
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	for i := 0; i < 3; i++ {
		if err := wait(ctx, "http://localhost:8088/search?q=c"); err != nil {
			t.Fatalf("a custom server was held back: %v", err)
		}
	}
}

func TestWaitGivesUpWhenTheContextEnds(t *testing.T) {
	old := limiter
	limiter = rate.NewLimiter(rate.Every(time.Hour), 1)
	t.Cleanup(func() { limiter = old })
	_ = wait(context.Background(), DefaultSearchURL)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if err := wait(ctx, DefaultSearchURL); err == nil {
		t.Fatal("Wait must fail once the context is done")
	}
}

// The address lives here and nowhere else, so one setting and one limit cover
// every caller. This walks the repo's Go source and fails on a stray copy.
func TestNoOtherPackageHardcodesThePublicServer(t *testing.T) {
	fsys := os.DirFS(filepath.Join("..", ".."))
	var strays []string
	walkErr := fs.WalkDir(fsys, ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		if path == "internal/nominatim/nominatim.go" {
			return nil
		}
		b, rerr := fs.ReadFile(fsys, path)
		if rerr != nil {
			return rerr
		}
		if strings.Contains(string(b), "nominatim.openstreetmap.org") {
			strays = append(strays, path)
		}
		return nil
	})
	if walkErr != nil {
		t.Fatalf("the source scan could not read the repo: %v", walkErr)
	}
	if len(strays) > 0 {
		t.Fatalf("hardcoded Nominatim address outside internal/nominatim: %v", strays)
	}
}
