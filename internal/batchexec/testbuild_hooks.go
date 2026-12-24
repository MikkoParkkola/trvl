package batchexec

import (
	"net/http"
	"time"
)

// TEST BRANCH ONLY (MIK-11488 tests T2 and T3; this branch is never merged).
// Hooks that the build-tagged files set; in a build without those tags they
// keep today's behaviour exactly.

// flightsPageDefaultPause, when set, replaces trvl's default pause after a
// refused results page that named no wait. Only the T2 build
// (google_pause_t2.go, -tags trvl_t2pause) sets it. A wait Google names is
// never shortened: armPageStop uses this only when Google named none.
var flightsPageDefaultPause time.Duration

// pageTransportHook wraps the results-page transport. Only the T3 build
// (google_session_t3.go, -tags trvl_t3session) sets it; nil keeps today's
// client unchanged.
var pageTransportHook func(http.RoundTripper) http.RoundTripper
