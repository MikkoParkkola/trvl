package selfupdate

import (
	"runtime/debug"
	"testing"
)

func info(v string) func() (*debug.BuildInfo, bool) {
	return func() (*debug.BuildInfo, bool) {
		return &debug.BuildInfo{Main: debug.Module{Path: "github.com/MikkoParkkola/trvl", Version: v}}, true
	}
}

// go install …@vX.Y.Z skips goreleaser's -ldflags, so the stamp stays "dev";
// the module version in the build info is the real release (#918).
func TestResolveVersion(t *testing.T) {
	noInfo := func() (*debug.BuildInfo, bool) { return nil, false }
	cases := []struct {
		name, stamped string
		read          func() (*debug.BuildInfo, bool)
		want          string
	}{
		{"stamped release wins", "1.29.1", info("v1.28.6"), "1.29.1"},
		{"go install tag", "dev", info("v1.29.0"), "1.29.0"},
		{"empty stamp", "", info("v1.29.0"), "1.29.0"},
		{"go build in a checkout", "dev", info("(devel)"), "dev"},
		{"no build info", "dev", noInfo, "dev"},
		{"empty module version", "dev", info(""), "dev"},
		{"pseudo version kept", "dev", info("v0.0.0-20261204120000-abcdef123456"), "0.0.0-20261204120000-abcdef123456"},
	}
	for _, c := range cases {
		if got := ResolveVersion(c.stamped, c.read); got != c.want {
			t.Errorf("%s: ResolveVersion(%q) = %q, want %q", c.name, c.stamped, got, c.want)
		}
	}
}
