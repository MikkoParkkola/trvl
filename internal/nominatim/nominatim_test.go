package nominatim

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/time/rate"
)

func TestSearchURLUsesTheEnvSettingOnlyWhenItIsAUsableURL(t *testing.T) {
	cases := []struct{ env, want string }{
		{"", DefaultSearchURL},
		{"   ", DefaultSearchURL},
		{"not a url", DefaultSearchURL},
		{"ftp://example.test/search", DefaultSearchURL},
		{"https://", DefaultSearchURL},
		{"http://localhost:8088/search", "http://localhost:8088/search"},
		{"https://geo.example.test/search", "https://geo.example.test/search"},
	}
	for _, c := range cases {
		t.Setenv(EnvURL, c.env)
		if got := SearchURL(); got != c.want {
			t.Errorf("%s=%q: SearchURL = %q, want %q", EnvURL, c.env, got, c.want)
		}
	}
}

func TestWaitSpacesPublicServerRequestsAndLeavesOtherServersAlone(t *testing.T) {
	old := limiter
	limiter = rate.NewLimiter(rate.Every(150*time.Millisecond), 1)
	t.Cleanup(func() { limiter = old })

	ctx := context.Background()
	if err := Wait(ctx, DefaultSearchURL+"?q=a"); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	if err := Wait(ctx, DefaultSearchURL+"?q=b"); err != nil {
		t.Fatal(err)
	}
	if d := time.Since(start); d < 100*time.Millisecond {
		t.Errorf("second public request waited only %v", d)
	}
	start = time.Now()
	for i := 0; i < 3; i++ {
		if err := Wait(ctx, "http://localhost:8088/search?q=c"); err != nil {
			t.Fatal(err)
		}
	}
	if d := time.Since(start); d > 50*time.Millisecond {
		t.Errorf("a custom server was throttled: %v", d)
	}
}

func TestWaitGivesUpWhenTheContextEnds(t *testing.T) {
	old := limiter
	limiter = rate.NewLimiter(rate.Every(time.Hour), 1)
	t.Cleanup(func() { limiter = old })
	_ = Wait(context.Background(), DefaultSearchURL)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if err := Wait(ctx, DefaultSearchURL); err == nil {
		t.Fatal("Wait must fail once the context is done")
	}
}

// The address lives here and nowhere else, so one setting and one limit cover
// every caller. This walks the repo's Go source and fails on a stray copy.
func TestNoOtherPackageHardcodesThePublicServer(t *testing.T) {
	fsys := os.DirFS(filepath.Join("..", ".."))
	var strays []string
	_ = fs.WalkDir(fsys, ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		if path == "internal/nominatim/nominatim.go" {
			return nil
		}
		b, rerr := fs.ReadFile(fsys, path)
		if rerr == nil && strings.Contains(string(b), "nominatim.openstreetmap.org") {
			strays = append(strays, path)
		}
		return nil
	})
	if len(strays) > 0 {
		t.Fatalf("hardcoded Nominatim address outside internal/nominatim: %v", strays)
	}
}
