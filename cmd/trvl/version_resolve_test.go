package main

import (
	"runtime/debug"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/selfupdate"
)

// Version must already hold the resolved value when commands run, so a
// `go install …@vX.Y.Z` build reports its tag (#918). The test binary has no
// release tag, so both sides resolve to the same value; removing the init
// call would leave Version at the raw stamp and diverge for a tagged build.
func TestVersionIsResolvedAtInit(t *testing.T) {
	if want := selfupdate.ResolveVersion("dev", debug.ReadBuildInfo); Version != want {
		t.Errorf("Version = %q, want the resolved %q", Version, want)
	}
	if Version == "" {
		t.Error("Version is empty")
	}
}
