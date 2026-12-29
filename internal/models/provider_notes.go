package models

import (
	"fmt"
	"strings"
	"time"
)

// FareAgeLines says how old the fares of a stored answer are, one line
// per row that carries retrieved_at: "Google fares from 11:05, 2 h ago". The
// clock and zone come from the caller, so the time reads in the user's own.
func FareAgeLines(statuses []ProviderStatus, now time.Time, loc *time.Location) string {
	var lines []string
	for _, st := range statuses {
		at, err := time.Parse(time.RFC3339, st.RetrievedAt)
		if err != nil {
			continue
		}
		source := "Google"
		if strings.HasSuffix(st.ID, "skiplagged") {
			source = "Skiplagged"
		}
		lines = append(lines, fmt.Sprintf("%s fares from %s, %s ago", source, at.In(loc).Format("15:04"), fareAge(now.Sub(at))))
	}
	return strings.Join(lines, "\n")
}

// GoogleAnswered reports whether Google Flights answered a search, with fares
// or with none: false when it refused, failed or was not asked.
func GoogleAnswered(statuses []ProviderStatus) bool {
	for _, st := range statuses {
		answered := st.Status == StatusOK || st.Status == StatusCheckedHit || st.Status == StatusCheckedNoHit
		if answered && (st.ID == "google_flights" || strings.HasSuffix(st.ID, ":google_flights")) { // native_roundtrip:google_flights
			return true
		}
	}
	return false
}

func fareAge(d time.Duration) string {
	switch mins := int(d / time.Minute); {
	case mins < 1:
		return "under 1 min"
	case mins < 60:
		return fmt.Sprintf("%d min", mins)
	case mins%60 == 0:
		return fmt.Sprintf("%d h", mins/60)
	default:
		return fmt.Sprintf("%d h %d min", mins/60, mins%60)
	}
}

// FixHintFilterUnsupported marks a stated limitation (MIK-11488): a requested
// filter was not applied by this source (Google Flights' results page has no
// field for it). The FixHint names the filters.
const FixHintFilterUnsupported = "FILTER_UNSUPPORTED"

// FixHintFilterAppliedLocally marks the other stated limitation: a requested
// filter the source could not apply was applied by trvl to that source's
// rows only, so matches outside them were not seen. Used when no filter was
// left unapplied (FILTER_UNSUPPORTED then wins, its FixHint naming both).
const FixHintFilterAppliedLocally = "FILTER_APPLIED_LOCALLY"

// FixHintRowsLeftOut marks a source whose rows the result does not all show:
// the FixHint says how many were left out and by which rule.
const FixHintRowsLeftOut = "ROWS_LEFT_OUT"

// FixHintGoogleNotAsked marks a search that did not ask Google Flights
// because its user action's one Google page was not its to spend: the
// FixHint says why (MIK-11488 RT.7).
const FixHintGoogleNotAsked = "GOOGLE_NOT_ASKED"

// FixHintLateFares marks a source that was still answering when the prices
// were shown; a search for that source alone gets its fares.
const FixHintLateFares = "LATE_FARES"

// FixHintGoogleRetryLink marks a Google Flights row without fares: its
// FixHint says when Google can be asked again and gives the page to open in a
// browser (MIK-11488).
const FixHintGoogleRetryLink = "GOOGLE_RETRY_LINK"

// FixHintNeedsBrowser marks a source that dropped out because it answers only
// through a real browser and trvl had none to use: the FixHint says what to
// install or switch on (MIK-11605).
const FixHintNeedsBrowser = "NEEDS_BROWSER"

// NoBrowserHint is the FixHint of a source that found no installed browser.
const NoBrowserHint = "this site answers only through a real browser, and none was found on this computer. Install Chrome, Chromium, Brave or Edge, then search again"

// noteCodes are the FixHint codes printed as stated limitations.
var noteCodes = map[string]bool{
	FixHintFilterUnsupported: true, FixHintFilterAppliedLocally: true,
	FixHintRowsLeftOut: true, FixHintGoogleNotAsked: true, FixHintGoogleRetryLink: true,
}

// ProviderNoteLines lists a search's stated limitations: a provider that could
// not honour part of the search, or a part Google Flights was not asked for.
// Printed whatever the provider's status, never left only in JSON. "" when
// there is none.
func ProviderNoteLines(statuses []ProviderStatus) string {
	var lines []string
	for _, st := range statuses {
		if !noteCodes[st.FixHintCode] {
			continue
		}
		name := st.Name
		if name == "" {
			name = st.ID
		}
		lines = append(lines, "- "+name+": "+st.FixHint)
	}
	if len(lines) == 0 {
		return ""
	}
	return "Not covered by this search:\n" + strings.Join(lines, "\n")
}
