package selfupdate

import (
	"runtime/debug"
	"strings"
)

// ResolveVersion returns the build-time stamp, or, when the stamp is missing
// or "dev", the main module version from the build info. `go install
// …@vX.Y.Z` never applies goreleaser's -ldflags, so without this fallback a
// Go-installed release reports "dev" and never sees an update (#918). A
// checkout build reports "(devel)" and stays "dev".
func ResolveVersion(stamped string, read func() (*debug.BuildInfo, bool)) string {
	if stamped != "" && stamped != "dev" {
		return stamped
	}
	if info, ok := read(); ok && info != nil {
		if v := info.Main.Version; v != "" && v != "(devel)" {
			return strings.TrimPrefix(v, "v")
		}
	}
	return "dev"
}
