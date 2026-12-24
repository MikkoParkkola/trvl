//go:build trvl_t2pause

package batchexec

import "time"

// TEST BUILD ONLY (MIK-11488 test T2). Built only with -tags trvl_t2pause,
// never in a release: it sets trvl's own default pause after a refused
// results page to 5 minutes, so T2 can probe 5, 10 and 15 minutes after a
// refusal. A wait Google names is never shortened (armPageStop).
func init() { flightsPageDefaultPause = 5 * time.Minute }
