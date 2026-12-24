package models

import "strings"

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

// FixHintGoogleRetryLink marks a Google Flights row without fares: its
// FixHint says when Google can be asked again and gives the page to open in a
// browser (MIK-11488).
const FixHintGoogleRetryLink = "GOOGLE_RETRY_LINK"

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
